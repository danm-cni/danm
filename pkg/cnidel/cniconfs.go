package cnidel

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"

	danmtypes "github.com/danm-cni/danm/crd/apis/danm/v1"
	nadclientset "github.com/danm-cni/danm/crd/client/nad/clientset/versioned"
	"github.com/danm-cni/danm/pkg/datastructs"
	"github.com/danm-cni/danm/pkg/mtu"
	"github.com/danm-cni/danm/pkg/netcontrol"
	sriov_utils "github.com/k8snetworkplumbingwg/sriov-cni/pkg/utils"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/tools/clientcmd"
)

var CreateNadClient = func(kubeConfig string) (nadclientset.Interface, error) {
	config, err := clientcmd.BuildConfigFromFlags("", kubeConfig)
	if err != nil {
		return nil, err
	}
	return nadclientset.NewForConfig(config)
}

func ResolveCniConfigRef(ref danmtypes.CniConfigRef, defaultNamespace string) (danmtypes.CniConfigRef, error) {
	if ref.Namespace == "" {
		ref.Namespace = defaultNamespace
	}
	if ref.Namespace == "" {
		return ref, errors.New("namespace of NetworkAttachmentDefinition:" + ref.Name + " cannot be determined")
	}
	if errs := validation.IsDNS1123Label(ref.Namespace); len(errs) > 0 {
		return ref, errors.New("invalid NetworkAttachmentDefinition namespace:" + ref.Namespace + " :" + strings.Join(errs, ","))
	}
	if errs := validation.IsDNS1123Subdomain(ref.Name); len(errs) > 0 {
		return ref, errors.New("invalid NetworkAttachmentDefinition name:" + ref.Name + " :" + strings.Join(errs, ","))
	}
	return ref, nil
}

// This function creates CNI configuration for all static-level backends
// The CNI binary matching with NetworkType is invoked with the CNI config file matching with NetworkID parameter
func getStaticCniConfig(netConf *datastructs.NetConf, netInfo *danmtypes.DanmNet, ipamOptions datastructs.IpamConfig) ([]byte, error) {
	var (
		rawConfig []byte
		err       error
	)
	if netInfo.Spec.Options.CniConfig != (danmtypes.CniConfigRef{}) {
		rawConfig, err = readNadCniConfig(netConf.Kubeconfig, netInfo)
	} else {
		rawConfig, err = readFileCniConfig(netConf.CniConfigDir, netInfo)
	}
	if err != nil {
		return nil, err
	}
	rawConfig = netcontrol.PatchCniConf(rawConfig, "name", netInfo.Spec.NetworkID)
	hostDevice := netcontrol.DetermineHostDeviceName(netInfo)
	if hostDevice != "" {
		rawConfig = netcontrol.PatchCniConf(rawConfig, "master", hostDevice)
	}
	//Only overwrite "ipam" of the static CNI config if user wants
	if len(ipamOptions.Ips) > 0 {
		ipamRaw, _ := json.Marshal(ipamOptions)
		ipamInGenericFormat := map[string]interface{}{}
		json.Unmarshal(ipamRaw, &ipamInGenericFormat)
		rawConfig = netcontrol.PatchCniConf(rawConfig, "ipam", ipamInGenericFormat)
	}
	//Many baseline CNI plugins support "mtu" top level key so might as well patch it in on a best effort basis
	//The skeleton used by CNI plugins main usually ignores unknown keys so this should be generally harmless
	if netInfo.Spec.Options.Mtu > 0 {
		rawConfig = netcontrol.PatchCniConf(rawConfig, "mtu", netInfo.Spec.Options.Mtu)
	}
	return rawConfig, nil
}

func readFileCniConfig(cniconfDir string, netInfo *danmtypes.DanmNet) ([]byte, error) {
	cniConfig := netInfo.Spec.NetworkID
	rawConfig, err := os.ReadFile(cniconfDir + "/" + cniConfig + ".conf")
	if err != nil {
		return nil, errors.New("Could not load CNI config file: " + cniConfig + ".conf for plugin:" + netInfo.Spec.NetworkType + " from directory:" + cniconfDir)
	}
	return rawConfig, nil
}

func readNadCniConfig(kubeConfig string, netInfo *danmtypes.DanmNet) ([]byte, error) {
	ref, err := ResolveCniConfigRef(netInfo.Spec.Options.CniConfig, netInfo.ObjectMeta.Namespace)
	if err != nil {
		return nil, err
	}
	namespace, name := ref.Namespace, ref.Name
	nadClient, err := CreateNadClient(kubeConfig)
	if err != nil {
		return nil, errors.New("cannot create NetworkAttachmentDefinition REST client due to error:" + err.Error())
	}
	nad, err := nadClient.K8sCniCncfIoV1().NetworkAttachmentDefinitions(namespace).Get(context.TODO(), name, meta_v1.GetOptions{})
	if err != nil {
		return nil, errors.New("Could not load CNI config from NetworkAttachmentDefinition:" + namespace + "/" + name + " for plugin:" + netInfo.Spec.NetworkType + " because:" + err.Error())
	}
	var genericConfig map[string]interface{}
	err = json.Unmarshal([]byte(nad.Spec.Config), &genericConfig)
	if err != nil {
		return nil, errors.New("CNI config of NetworkAttachmentDefinition:" + namespace + "/" + name + " is invalid:" + err.Error())
	}
	if _, isConfList := genericConfig["plugins"]; isConfList {
		return nil, errors.New("CNI config of NetworkAttachmentDefinition:" + namespace + "/" + name + " is a conflist, but only single plugin configs are supported for static delegates")
	}
	return []byte(nad.Spec.Config), nil
}

// This function creates CNI configuration for the dynamic-level SR-IOV backend
func getSriovCniConfig(netInfo *danmtypes.DanmNet, ipamOptions datastructs.IpamConfig, ep *danmtypes.DanmEp, cniVersion string) ([]byte, error) {
	var sriovConfig SriovNet
	// initialize common fields of "github.com/containernetworking/cni/pkg/types".NetConf
	sriovConfig.CNIVersion = cniVersion
	sriovConfig.Name = netInfo.Spec.NetworkID
	sriovConfig.Type = "sriov"
	pfname, err := sriov_utils.GetPfName(ep.Spec.Iface.DeviceID)
	if err != nil {
		return nil, errors.New("failed to get the name of the sriov PF for device " + ep.Spec.Iface.DeviceID + " due to:" + err.Error())
	}
	sriovConfig.Master = pfname
	sriovConfig.Vlan = netInfo.Spec.Options.Vlan
	sriovConfig.DeviceID = ep.Spec.Iface.DeviceID
	if len(ipamOptions.Ips) > 0 {
		sriovConfig.Ipam = ipamOptions
	}
	rawConfig, err := json.Marshal(sriovConfig)
	if err != nil {
		return nil, errors.New("Error putting together CNI config for SR-IOV plugin: " + err.Error())
	}
	return rawConfig, nil
}

// This function creates CNI configuration for the dynamic-level MACVLAN backend
func getMacvlanCniConfig(netInfo *danmtypes.DanmNet, ipamOptions datastructs.IpamConfig, ep *danmtypes.DanmEp, cniVersion string) ([]byte, error) {
	var macvlanConfig MacvlanNet
	// initialize common fields of "github.com/containernetworking/cni/pkg/types".NetConf
	macvlanConfig.CNIVersion = cniVersion
	macvlanConfig.Name = netInfo.Spec.NetworkID
	// initialize MacvlanNet specific fields:
	macvlanConfig.Master = netcontrol.DetermineHostDeviceName(netInfo)
	macvlanConfig.Mode = "bridge" //TODO: make these params configurable if required
	macvlanConfig.MTU = mtu.GetMtuForNet(netInfo)
	if len(ipamOptions.Ips) > 0 {
		macvlanConfig.Ipam = ipamOptions
	}
	rawConfig, err := json.Marshal(macvlanConfig)
	if err != nil {
		return nil, errors.New("Error putting together CNI config for MACVLAN plugin: " + err.Error())
	}
	return rawConfig, nil
}
