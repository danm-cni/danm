package admit_tests

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	danmtypes "github.com/danm-cni/danm/crd/apis/danm/v1"
	nadtypes "github.com/danm-cni/danm/crd/apis/k8s.cni.cncf.io/v1"
	nadfake "github.com/danm-cni/danm/crd/client/nad/clientset/versioned/fake"
	"github.com/danm-cni/danm/pkg/admit"
	"github.com/danm-cni/danm/pkg/netcontrol"
	stubs "github.com/danm-cni/danm/test/stubs/danm"
	httpstub "github.com/danm-cni/danm/test/stubs/http"
	"github.com/danm-cni/danm/test/utils"
	"github.com/danm-cni/danm/test/utils/webhook"
	"k8s.io/api/admission/v1beta1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	DnetType = "DanmNet"
	TnetType = "TenantNetwork"
	CnetType = "ClusterNetwork"
)

var validateNetworkTcs = []struct {
	tcName                    string
	oldNetName                string
	newNetName                string
	neType                    string
	opType                    v1beta1.Operation
	tconf                     []danmtypes.TenantConfig
	eps                       []danmtypes.DanmEp
	isErrorExpected           bool
	expectedPatches           []admit.Patch
	timesUpdateShouldBeCalled int
}{
	{"EmptyRequest", "", "", "", "", nil, nil, true, nil, 0},
	{"MalformedOldObject", "malformed", "", "", "", nil, nil, true, nil, 0},
	{"MalformedNewObject", "", "malformed", "", "", nil, nil, true, nil, 0},
	{"ObjectWithInvalidType", "", "invalid-type", "", "", nil, nil, true, nil, 0},
	{"Ipv4RouteWithoutCidrDNet", "", "no-cidr", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv4RouteWithoutCidrTNet", "", "no-cidr", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv4RouteWithoutCidrCNet", "", "no-cidr", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv4InvalidCidrDNet", "", "invalid-cidr", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv4InvalidCidrTNet", "", "invalid-cidr", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv4InvalidCidrCNet", "", "invalid-cidr", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv4TooBigCidrDNet", "", "long-cidr", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv4TooBigCidrTNet", "", "long-cidr", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv4TooBigCidrCNet", "", "long-cidr", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv4GwOutsideCidrDNet", "", "gw-outside-cidr", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv4GwOutsideCidrTNet", "", "gw-outside-cidr", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv4GwOutsideCidrCNet", "", "gw-outside-cidr", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv6RouteWithoutCidrDNet", "", "no-net6", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv6RouteWithoutCidrTNet", "", "no-net6", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv6RouteWithoutCidrCNet", "", "no-net6", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv6InvalidCidrDNet", "", "invalid-net6", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv6InvalidCidrTNet", "", "invalid-net6", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv6InvalidCidrCNet", "", "invalid-net6", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv6GwOutsideCidrDNet", "", "gw-outside-net6", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv6GwOutsideCidrTNet", "", "gw-outside-net6", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv6GwOutsideCidrCNet", "", "gw-outside-net6", CnetType, "", nil, nil, true, nil, 0},
	{"InvalidVidsDNet", "", "invalid-vids", DnetType, "", nil, nil, true, nil, 0},
	{"InvalidVidsCNet", "", "invalid-vids", CnetType, "", nil, nil, true, nil, 0},
	{"MissingNidDNet", "", "missing-nid", DnetType, "", nil, nil, true, nil, 0},
	{"MissingNidCNet", "", "missing-nid", CnetType, "", nil, nil, true, nil, 0},
	{"TooLongNidWithDynamicNeTypeDNet", "", "long-nid", DnetType, "", nil, nil, true, nil, 0},
	{"TooLongNidWithDynamicNeTypeCNet", "", "long-nid", CnetType, "", nil, nil, true, nil, 0},
	{"WithAllowedTenantsDefinedDNet", "", "with-allowed-tenants", DnetType, "", nil, nil, true, nil, 0},
	{"WithAllowedTenantsDefinedTNet", "", "with-allowed-tenants", TnetType, "", nil, nil, true, nil, 0},
	{"SriovWithoutDevicePoolDNet", "", "sriov-without-dp", DnetType, "", nil, nil, true, nil, 0},
	{"SriovWithoutDevicePoolTNet", "", "sriov-without-dp", TnetType, "", nil, nil, true, nil, 0},
	{"SriovWithoutDevicePoolCNet", "", "sriov-without-dp", CnetType, "", nil, nil, true, nil, 0},
	{"SriovWithDeviceDNet", "", "sriov-with-device", DnetType, "", nil, nil, true, nil, 0},
	{"SriovWithDeviceTNet", "", "sriov-with-device", TnetType, "", nil, nil, true, nil, 0},
	{"SriovWithDeviceCNet", "", "sriov-with-device", CnetType, "", nil, nil, true, nil, 0},
	{"SriovWithDevicePlusDpDNet", "", "sriov-with-dp-and-device", DnetType, "", nil, nil, true, nil, 0},
	{"SriovWithDevicePlusDpTNet", "", "sriov-with-dp-and-device", TnetType, "", nil, nil, true, nil, 0},
	{"SriovWithDevicePlusDpCNet", "", "sriov-with-dp-and-device", CnetType, "", nil, nil, true, nil, 0},
	{"IpvlanWithDevicePlusDpDNet", "", "ipvlan-with-dp-and-device", DnetType, "", nil, nil, true, nil, 0},
	{"IpvlanWithDevicePlusDpTNet", "", "ipvlan-with-dp-and-device", TnetType, "", nil, nil, true, nil, 0},
	{"IpvlanWithDevicePlusDpCNet", "", "ipvlan-with-dp-and-device", CnetType, "", nil, nil, true, nil, 0},
	{"AllocDuringCreateDNet", "", "alloc-without-cidr", DnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"AllocDuringCreateTNet", "", "alloc-without-cidr", TnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"AllocDuringCreateCNet", "", "alloc-without-cidr", CnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"AllocationPoolWithoutCidrDNet", "alloc-without-cidr", "alloc-without-cidr", DnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"AllocationPoolWithoutCidrTNet", "alloc-without-cidr", "alloc-without-cidr", TnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"AllocationPoolWithoutCidrCNet", "alloc-without-cidr", "alloc-without-cidr", CnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"AllocationPoolStartOutsideCidrDNet", "", "allocstart-outside-cidr", DnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolStartOutsideCidrTNet", "", "allocstart-outside-cidr", TnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolStartOutsideCidrCNet", "", "allocstart-outside-cidr", CnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolEndOutsideCidrDNet", "", "allocend-outside-cidr", DnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolEndOutsideCidrTNet", "", "allocend-outside-cidr", TnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolEndOutsideCidrCNet", "", "allocend-outside-cidr", CnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolWithoutAnyIpDNet", "", "no-free-ip", DnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolWithoutAnyIpTNet", "", "no-free-ip", TnetType, "", nil, nil, true, nil, 0},
	{"AllocationPoolWithoutAnyIpCNet", "", "no-free-ip", CnetType, "", nil, nil, true, nil, 0},
	{"CreateWithVlanTNet", "", "tnet-vlan", TnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"CreateWithVxlanTNet", "", "tnet-vxlan", TnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"UpdateWithVlanTNet", "", "tnet-vlan", TnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"UpdateWithVxlanTNet", "", "tnet-vxlan", TnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"UpdateWithDeviceTNet", "", "tnet-device", TnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"UpdateWithDevicePoolTNet", "", "tnet-dp", TnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"NoNeTypeCreateSuccess", "", "no-netype", DnetType, v1beta1.Create, nil, nil, false, neTypeAndAlloc, 0},
	{"NoNeTypeUpdateSuccess", "no-netype-update", "no-netype-update", CnetType, v1beta1.Update, nil, nil, false, onlyNeType, 0},
	{"L2NoPatchSuccess", "", "l2-with-allowedtenants", CnetType, v1beta1.Create, nil, nil, false, nil, 0},
	{"NoTConfForTNet", "", "l2", TnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"DeviceNotAllowedForTnet", "", "l2", TnetType, v1beta1.Create, oneDev, nil, true, nil, 0},
	{"DevicePoolNotAllowedForTnet", "", "tnet-dp", TnetType, v1beta1.Create, oneDev, nil, true, nil, 0},
	{"NoDevicesForRandomTnets", "", "no-netype", TnetType, v1beta1.Create, oneDevPool, nil, true, nil, 0},
	{"NoFreeVnisForTnet", "", "tnet-device", TnetType, v1beta1.Create, oneDev, nil, true, nil, 0},
	{"DeviceAndVlanTnetSuccess", "", "tnet-ens3", TnetType, v1beta1.Create, twoDevs, nil, false, allocAndVlan, 1},
	{"DeviceAndVxlanTnetSuccess", "", "tnet-ens4", TnetType, v1beta1.Create, twoDevs, nil, false, allocAndVxlan, 1},
	{"DevicePoolAndVlanTnetSuccess", "", "tnet-ens1f0", TnetType, v1beta1.Create, twoDevPools, nil, false, allocAndVlan, 1},
	{"DevicePoolAndVxlanTnetSuccess", "", "tnet-ens1f1", TnetType, v1beta1.Create, twoDevPools, nil, false, allocAndVxlan, 1},
	{"RandomDeviceAndVxlanTnetSuccess", "", "tnet-random", TnetType, v1beta1.Create, randomDev, nil, false, allocAndVxlanAndDevice, 1},
	{"FlannelWithNidOverwriteTnetSuccess", "", "flannel-with-name", TnetType, v1beta1.Create, nidMappings, nil, false, onlyNid, 0},
	{"FlannelWithNidSettingTnetSuccess", "", "flannel-without-name", TnetType, v1beta1.Create, nidMappings, nil, false, onlyNid, 0},
	{"IpvlanWithNidSettingTnetSuccess", "", "ipvlan-without-name", TnetType, v1beta1.Create, nidMappings, nil, false, deviceAndNidAndVxlan, 1},
	{"CalicoWithoutNidTnet", "", "calico-without-name", TnetType, v1beta1.Create, nidMappings, nil, true, nil, 0},
	{"CannotModifyDueToErrorDNet", "vniOld", "vniNew", DnetType, v1beta1.Update, nil, errEp, true, nil, 0},
	{"CannotModifyDueToErrorCNet", "vniOld", "vniNew", CnetType, v1beta1.Update, nil, errEp, true, nil, 0},
	{"OkayToModifyNoConnectionsDNet", "vniOld", "vniNew", DnetType, v1beta1.Update, nil, noMatchDnet, false, nil, 0},
	{"NotOkayToModifyVlanDNet", "vniOld", "vniNew", DnetType, v1beta1.Update, nil, matchDnet, true, nil, 0},
	{"NotOkayToModifyVlanCNet", "vniOld", "vniNew", CnetType, v1beta1.Update, nil, matchCnet, true, nil, 0},
	{"NotOkayToModifyVxlanDNet", "vxlanOld", "vxlanNew", DnetType, v1beta1.Update, nil, matchDnet2, true, nil, 0},
	{"NotOkayToModifyVxlanCNet", "vxlanOld", "vxlanNew", CnetType, v1beta1.Update, nil, matchCnet2, true, nil, 0},
	{"NotOkayToModifyDeviceDNet", "vniOld", "deviceNew", DnetType, v1beta1.Update, nil, matchDnet, true, nil, 0},
	{"NotOkayToModifyDeviceCNet", "vniOld", "deviceNew", CnetType, v1beta1.Update, nil, matchCnet, true, nil, 0},
	{"OkayToModifyRandomChangeCNet", "vniOld", "nidNew", CnetType, v1beta1.Update, nil, matchCnet, false, nil, 0},
	{"Ipv6ProvidedAsCidrDNet", "", "v6-as-cidr", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv6ProvidedAsCidrTNet", "", "v6-as-cidr", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv6ProvidedAsCidrCNet", "", "v6-as-cidr", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv4ProvidedAsNet6DNet", "", "v4-as-net6", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv4ProvidedAsNet6TNet", "", "v4-as-net6", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv4ProvidedAsNet6CNet", "", "v4-as-net6", CnetType, "", nil, nil, true, nil, 0},
	{"Ipv4ProvidedAsPool6CidrDNet", "", "v4-as-pool6", DnetType, "", nil, nil, true, nil, 0},
	{"Ipv4ProvidedAsPool6CidrTNet", "", "v4-as-pool6", TnetType, "", nil, nil, true, nil, 0},
	{"Ipv4ProvidedAsPool6CidrCNet", "", "v4-as-pool6", CnetType, "", nil, nil, true, nil, 0},
	{"InvalidPool6CidrDNet", "", "invalid-pool6", DnetType, "", nil, nil, true, nil, 0},
	{"InvalidPool6CidrTNet", "", "invalid-pool6", TnetType, "", nil, nil, true, nil, 0},
	{"InvalidPool6CidrCNet", "", "invalid-pool6", CnetType, "", nil, nil, true, nil, 0},
	{"Pool6CidrWithoutNet6DNet", "", "pool6-wo-net6", DnetType, "", nil, nil, true, nil, 0},
	{"Pool6CidrWithoutNet6TNet", "", "pool6-wo-net6", TnetType, "", nil, nil, true, nil, 0},
	{"Pool6CidrWithoutNet6CNet", "", "pool6-wo-net6", CnetType, "", nil, nil, true, nil, 0},
	{"CreateBigV6NetworkWithoutPool6DNet", "", "big-net6-without-pool6", DnetType, v1beta1.Create, nil, nil, false, v6Allocs, 0},
	{"CreateBigV6NetworkWithoutPool6TNet", "", "big-net6-without-pool6", TnetType, v1beta1.Create, randomDev, nil, false, v6AllocsForTnet, 1},
	{"CreateBigV6NetworkWithoutPool6CNet", "", "big-net6-without-pool6", CnetType, v1beta1.Create, nil, nil, false, v6Allocs, 0},
	{"CreateSmallV6NetworkWithoutPool6DNet", "", "small-net6-without-pool6", DnetType, v1beta1.Create, nil, nil, false, v6Allocs, 0},
	{"CreateSmallV6NetworkWithoutPool6TNet", "", "small-net6-without-pool6", TnetType, v1beta1.Create, randomDev, nil, false, v6AllocsForTnet, 1},
	{"CreateSmallV6NetworkWithoutPool6CNet", "", "small-net6-without-pool6", CnetType, v1beta1.Create, nil, nil, false, v6Allocs, 0},
	{"V4PlusV6IsOverCapacity", "", "no-space-for-v6-alloc", DnetType, "", nil, nil, true, nil, 0},
	{"Pool6CidrBiggerThanNet6", "", "pool6-cidr-outside-net6", DnetType, "", nil, nil, true, nil, 0},
	{"InvalidPool6StartAddress", "", "invalid-pool6-start", DnetType, "", nil, nil, true, nil, 0},
	{"Pool6StartAddressMatchesEnd", "", "pool6-end-equals-start", DnetType, "", nil, nil, true, nil, 0},
	{"NotOkayToLowerExplicitMtuConnectedDNet", "mtuOld", "mtuNew", DnetType, v1beta1.Update, nil, mtuDnet, true, nil, 0},
	{"NotOkayToLowerExplicitMtuConnectedTNet", "mtuOld", "mtuNew", TnetType, v1beta1.Update, nidMappings, mtuTnet, true, nil, 0},
	{"NotOkayToLowerExplicitMtuConnectedCNet", "mtuOld", "mtuNew", CnetType, v1beta1.Update, nil, mtuCnet, true, nil, 0},
	{"OkayToLowerExplicitMtuEmptyDNet", "mtuOld", "mtuNew", DnetType, v1beta1.Update, nil, nil, false, nil, 0},
	{"OkayToLowerExplicitMtuEmptyTNet", "mtuOld", "mtuNew", TnetType, v1beta1.Update, nidMappings, nil, false, onlyNid, 0},
	{"OkayToLowerExplicitMtuEmptyCNet", "mtuOld", "mtuNew", CnetType, v1beta1.Update, nil, nil, false, nil, 0},
	{"OkayToIncreaseExplicitMtuConnectedDNet", "mtuOld", "mtuNewGiga", DnetType, v1beta1.Update, nil, mtuDnet, false, nil, 0},
	{"OkayToIncreaseExplicitMtuConnectedTNet", "mtuOld", "mtuNewGiga", TnetType, v1beta1.Update, nidMappings, mtuTnet, false, onlyNid, 0},
	{"OkayToIncreaseExplicitMtuConnectedCNet", "mtuOld", "mtuNewGiga", CnetType, v1beta1.Update, nil, mtuCnet, false, nil, 0},
	{"NotOkayToAccidentallyLowerExplicitMtuConnectedDNet", "mtuOldZero", "mtuNewLow", DnetType, v1beta1.Update, nil, mtuDnet, true, nil, 0},
	{"NotOkayToAccidentallyLowerExplicitMtuConnectedTNet", "mtuOldZero", "mtuNewLow", TnetType, v1beta1.Update, nidMappings, mtuTnet, true, nil, 0},
	{"NotOkayToAccidentallyLowerExplicitMtuConnectedCNet", "mtuOldZero", "mtuNewLow", CnetType, v1beta1.Update, nil, mtuCnet, true, nil, 0},
	{"OkayToUnsetExplicitMtuCNet", "mtuNewLow", "mtuOldZero", CnetType, v1beta1.Update, nil, mtuCnet, false, nil, 0},
	{"CreateStaticCnetWithVxlan", "", "cnet-vxlan", CnetType, v1beta1.Create, nil, nil, false, nil, 0},
	{"CreateStaticTnetWithVxlan", "", "tnet-static-vxlan", TnetType, v1beta1.Create, twoDevs, nil, false, allocAndPoolAndVxlan, 1},
	{"TNetFasttrackAllocUpdate", "alloc-without-cidr", "new-alloc-without-cidr", TnetType, v1beta1.Update, nil, nil, false, nil, 0},
	{"TNetFasttrackLip6Update", "alloc6-lip-without-cidr", "new-alloc6-lip-without-cidr", TnetType, v1beta1.Update, nil, nil, false, nil, 0},
	{"CniConfigExistingNadDNet", "", "cniconf", DnetType, v1beta1.Create, nil, nil, false, nil, 0},
	{"CniConfigExistingNadWithNamespaceDNet", "", "cniconf-own-ns", DnetType, v1beta1.Create, nil, nil, false, nil, 0},
	{"CniConfigExistingNadCNet", "", "cniconf-own-ns", CnetType, v1beta1.Create, nil, nil, false, nil, 0},
	{"CniConfigNamespaceSubstitutedTNet", "", "cniconf", TnetType, v1beta1.Create, nidMappings, nil, false, onlyCniConfig, 0},
	{"CniConfigForeignNamespaceSubstitutedTNet", "", "cniconf-foreign-ns", TnetType, v1beta1.Create, nidMappings, nil, false, onlyCniConfig, 0},
	{"CniConfigOwnNamespaceTNet", "", "cniconf-own-ns", TnetType, v1beta1.Create, nidMappings, nil, false, nil, 0},
	{"CniConfigNadOnlyInForeignNamespaceTNet", "", "cniconf-foreign-only", TnetType, v1beta1.Create, nidMappings, nil, true, nil, 0},
	{"CniConfigReapplyWithoutNamespaceConnectedTNet", "cniconf-own-ns", "cniconf", TnetType, v1beta1.Update, nidMappings, cniconfTnet, false, onlyCniConfig, 0},
	{"CniConfigChangeConnectedTNet", "cniconf-own-ns", "cniconf-changed", TnetType, v1beta1.Update, nidMappings, cniconfTnet, true, nil, 0},
	{"CniConfigChangeEmptyTNet", "cniconf-own-ns", "cniconf-changed", TnetType, v1beta1.Update, nidMappings, nil, false, onlyCniConfig, 0},
	{"CniConfigMissingNadDNet", "", "cniconf-missing-nad", DnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"CniConfigForeignNamespaceDNet", "", "cniconf-foreign-ns", DnetType, v1beta1.Create, nil, nil, false, nil, 0},
	{"CniConfigNadOnlyInForeignNamespaceDNet", "", "cniconf-foreign-only", DnetType, v1beta1.Create, nil, nil, false, nil, 0},
	{"CniConfigMissingNadInForeignNamespaceDNet", "", "cniconf-foreign-missing", DnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"CniConfigWithoutNamespaceCNet", "", "cniconf", CnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"CniConfigInvalidRefDNet", "", "cniconf-invalid-ref", DnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"CniConfigDynamicBackendDNet", "", "cniconf-dynamic", DnetType, v1beta1.Create, nil, nil, true, nil, 0},
	{"CniConfigChangeEmptyDNet", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, nil, nil, false, nil, 0},
	{"CniConfigChangeToMissingNadEmptyDNet", "cniconf", "cniconf-missing-nad", DnetType, v1beta1.Update, nil, nil, true, nil, 0},
	{"CniConfigChangeConnectedDNet", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, nil, cniconfDnet, true, nil, 0},
	{"CniConfigAddConnectedDNet", "cniconf-none", "cniconf", DnetType, v1beta1.Update, nil, cniconfDnet, true, nil, 0},
	{"CniConfigRemoveConnectedDNet", "cniconf", "cniconf-none", DnetType, v1beta1.Update, nil, cniconfDnet, true, nil, 0},
	{"CniConfigRemoveEmptyDNet", "cniconf", "cniconf-none", DnetType, v1beta1.Update, nil, nil, false, nil, 0},
	{"CniConfigUnchangedConnectedDNet", "cniconf", "cniconf-mtu", DnetType, v1beta1.Update, nil, cniconfDnet, false, nil, 0},
	{"CniConfigOwnNamespaceAddedConnectedDNet", "cniconf", "cniconf-own-ns", DnetType, v1beta1.Update, nil, cniconfDnet, false, nil, 0},
	{"CniConfigChangeConnectedCNet", "cniconf-own-ns", "cniconf-own-ns-changed", CnetType, v1beta1.Update, nil, cniconfCnet, true, nil, 0},
}

var cniConfigAnnotationTcs = []struct {
	tcName             string
	oldNetName         string
	newNetName         string
	neType             string
	opType             v1beta1.Operation
	isDryRun           bool
	existingNets       utils.TestArtifacts
	markedNads         []string
	expectedPatches    []admit.Patch
	expectedMarkedNads []string
}{
	{"CreateMarksNadDNet", "", "cniconf", DnetType, v1beta1.Create, false, utils.TestArtifacts{}, nil, nil, []string{"bridge-nad"}},
	{"CreateMarksNadCNet", "", "cniconf-own-ns", CnetType, v1beta1.Create, false, utils.TestArtifacts{}, nil, nil, []string{"bridge-nad"}},
	{"CreateMarksNadTNet", "", "cniconf", TnetType, v1beta1.Create, false, utils.TestArtifacts{}, nil, onlyCniConfig, []string{"bridge-nad"}},
	{"DryRunCreateDoesNotMarkNad", "", "cniconf", DnetType, v1beta1.Create, true, utils.TestArtifacts{}, nil, nil, nil},
	{"CreateWithoutCniConfigDoesNotMarkNad", "", "cniconf-none", DnetType, v1beta1.Create, false, utils.TestArtifacts{}, nil, nil, nil},
	{"CreateKeepsAlreadyMarkedNad", "", "cniconf", DnetType, v1beta1.Create, false, utils.TestArtifacts{}, []string{"bridge-nad"}, nil, []string{"bridge-nad"}},
	{"ChangeMovesMarkDNet", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, false, selfRefDnets, []string{"bridge-nad"}, nil, []string{"other-bridge-nad"}},
	{"ChangeMovesMarkCNet", "cniconf-own-ns", "cniconf-own-ns-changed", CnetType, v1beta1.Update, false, utils.TestArtifacts{}, []string{"bridge-nad"}, nil, []string{"other-bridge-nad"}},
	{"ChangeMovesMarkTNet", "cniconf-own-ns", "cniconf-changed", TnetType, v1beta1.Update, false, utils.TestArtifacts{}, []string{"bridge-nad"}, onlyCniConfig, []string{"other-bridge-nad"}},
	{"ChangeKeepsMarkReferencedByOtherDNet", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, false, otherRefDnets, []string{"bridge-nad"}, nil, []string{"bridge-nad", "other-bridge-nad"}},
	{"ChangeKeepsMarkReferencedByOtherCNet", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, false, otherRefCnets, []string{"bridge-nad"}, nil, []string{"bridge-nad", "other-bridge-nad"}},
	{"ChangeKeepsMarkReferencedByOtherTNet", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, false, otherRefTnets, []string{"bridge-nad"}, nil, []string{"bridge-nad", "other-bridge-nad"}},
	{"ChangeUnmarksNadReferencedFromOtherNamespace", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, false, foreignRefDnets, []string{"bridge-nad"}, nil, []string{"other-bridge-nad"}},
	{"ChangeKeepsMarkReferencedByDNetOfOtherNamespace", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, false, crossNamespaceRefDnets, []string{"bridge-nad"}, nil, []string{"bridge-nad", "other-bridge-nad"}},
	{"RemoveUnmarksNadDNet", "cniconf", "cniconf-none", DnetType, v1beta1.Update, false, selfRefDnets, []string{"bridge-nad"}, nil, nil},
	{"RemoveKeepsMarkReferencedByOtherDNet", "cniconf", "cniconf-none", DnetType, v1beta1.Update, false, otherRefDnets, []string{"bridge-nad"}, nil, []string{"bridge-nad"}},
	{"DryRunChangeKeepsMark", "cniconf", "cniconf-changed", DnetType, v1beta1.Update, true, selfRefDnets, []string{"bridge-nad"}, nil, []string{"bridge-nad"}},
	{"UnchangedRefKeepsMark", "cniconf", "cniconf-mtu", DnetType, v1beta1.Update, false, selfRefDnets, []string{"bridge-nad"}, nil, []string{"bridge-nad"}},
	{"NamespacedRefEqualsImplicitRefDNet", "cniconf", "cniconf-own-ns", DnetType, v1beta1.Update, false, selfRefDnets, []string{"bridge-nad"}, nil, []string{"bridge-nad"}},
}

var (
	selfRefDnets = utils.TestArtifacts{TestNets: []danmtypes.DanmNet{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad"}}},
		},
	}}
	otherRefDnets = utils.TestArtifacts{TestNets: []danmtypes.DanmNet{
		selfRefDnets.TestNets[0],
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "other-ref", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad"}}},
		},
	}}
	foreignRefDnets = utils.TestArtifacts{TestNets: []danmtypes.DanmNet{
		selfRefDnets.TestNets[0],
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "other-ref", Namespace: "foreign"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad"}}},
		},
	}}
	crossNamespaceRefDnets = utils.TestArtifacts{TestNets: []danmtypes.DanmNet{
		selfRefDnets.TestNets[0],
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "other-ref", Namespace: "foreign"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad", Namespace: "cniconf-test"}}},
		},
	}}
	otherRefCnets = utils.TestArtifacts{TestNets: selfRefDnets.TestNets, TestCnets: []danmtypes.ClusterNetwork{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad", Namespace: "cniconf-test"}}},
		},
	}}
	otherRefTnets = utils.TestArtifacts{TestNets: selfRefDnets.TestNets, TestTnets: []danmtypes.TenantNetwork{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad", Namespace: "cniconf-test"}}},
		},
	}}
)

var (
	valNets = []danmtypes.DanmNet{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "malformed"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "invalid-type"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "DanmEp"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "no-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Routes: map[string]string{"10.20.0.0/24": "10.0.0.1"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "invalid-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Cidr: "192.168.1.0/a4"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "long-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Cidr: "10.0.0.0/7"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "gw-outside-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Cidr: "10.20.1.0/24", Routes: map[string]string{"10.20.20.0/24": "10.20.1.1", "10.20.30.0/24": "10.20.0.1"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "no-net6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Routes6: map[string]string{"2a00:8a00:a000:1193::/64": "2a00:8a00:a000:1192::"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "invalid-net6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2g00:8a00:a000:1193::/64"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "gw-outside-net6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2a00:8a00:a000:1193::/64", Routes6: map[string]string{"3a00:8a00:a000:1193::/64": "4a00:8a00:a000:1192::"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "invalid-vids"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Vlan: 50, Vxlan: 60}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "missing-nid"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "flannel"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "long-nid"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "abcdeftgasdf", Options: danmtypes.DanmNetOption{Vlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "with-allowed-tenants"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", AllowedTenants: []string{"tenant1", "tenant2"}, Options: danmtypes.DanmNetOption{Vlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "sriov-without-dp"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "sriov", NetworkID: "e2"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "sriov-with-device"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "sriov", NetworkID: "e2", Options: danmtypes.DanmNetOption{Device: "ens1f1"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "sriov-with-dp-and-device"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "sriov", NetworkID: "e2", Options: danmtypes.DanmNetOption{DevicePool: "nokia.k8s.io/sriov_ens1f1", Device: "ens1f1"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "ipvlan-with-dp-and-device"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{DevicePool: "nokia.k8s.io/sriov_ens1f1", Device: "ens1f1"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "alloc-without-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Alloc: "gAAAAAAAAAAAAAAE", Pool: danmtypes.IpPool{Start: "192.168.1.1"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "new-alloc-without-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Alloc: "gAAAAAAAAAAAAAAEEEE", Pool: danmtypes.IpPool{Start: "192.168.1.1"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "alloc6-lip-without-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Alloc6: "gAAAAAAAAAAAAAAE", Pool6: danmtypes.IpPoolV6{IpPool: danmtypes.IpPool{LastIp: "2001:db8:85a3::8a2e:370:7334"}}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "new-alloc6-lip-without-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Alloc6: "gAAAAAAAAAAAAAAEEEE", Pool6: danmtypes.IpPoolV6{IpPool: danmtypes.IpPool{LastIp: "2001:db8:85a3::8a2e:370:7335"}}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "allocstart-outside-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Pool: danmtypes.IpPool{Start: "192.168.1.63"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "allocend-outside-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Pool: danmtypes.IpPool{End: "192.168.1.128"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "no-free-ip"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Pool: danmtypes.IpPool{Start: "192.168.1.127", End: "192.168.1.127"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-vlan"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Vlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-vxlan"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Vxlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-device"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-dp"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{DevicePool: "nokia.k8s.io/sriov_ens1f0"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "no-netype"},
			Spec:       danmtypes.DanmNetSpec{NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Cidr: "192.168.1.64/26", Routes: map[string]string{"10.20.0.0/24": "192.168.1.64"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "no-netype-update"},
			Spec:       danmtypes.DanmNetSpec{NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Alloc: "gAAAAAE=", Pool: danmtypes.IpPool{Start: "192.168.1.65", End: "192.168.1.126"}, Cidr: "192.168.1.64/26", Routes: map[string]string{"10.20.0.0/24": "192.168.1.64"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "l2"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens3"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "l2-with-allowedtenants"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", AllowedTenants: []string{"tenant1", "tenant2"}, Options: danmtypes.DanmNetOption{Device: "ens3"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-ens3"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens3", Pool: danmtypes.IpPool{Start: "192.168.1.65", End: "192.168.1.126"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-ens4"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Pool: danmtypes.IpPool{Start: "192.168.1.65", End: "192.168.1.126"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-ens1f0"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "sriov", NetworkID: "e2", Options: danmtypes.DanmNetOption{DevicePool: "nokia.k8s.io/sriov_ens1f0", Pool: danmtypes.IpPool{Start: "192.168.1.65", End: "192.168.1.126"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-ens1f1"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "sriov", NetworkID: "e2", Options: danmtypes.DanmNetOption{DevicePool: "nokia.k8s.io/sriov_ens1f1", Pool: danmtypes.IpPool{Start: "192.168.1.65", End: "192.168.1.126"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-random"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "macvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Pool: danmtypes.IpPool{Start: "192.168.1.65", End: "192.168.1.126"}, Cidr: "192.168.1.64/26"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "flannel-with-name"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "flannel", NetworkID: "hupak"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "flannel-without-name"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "flannel"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "ipvlan-without-name"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "calico-without-name"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "calico"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "vniOld", Namespace: "vni-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "vniNew", Namespace: "vni-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vlan: 51}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "vxlanOld", Namespace: "vni-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "vxlanNew", Namespace: "vni-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 51}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "deviceNew", Namespace: "vni-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens5", Vlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "nidNew", Namespace: "vni-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "e2", Options: danmtypes.DanmNetOption{Device: "ens4", Vlan: 50}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "v6-as-cidr"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Cidr: "2a00:8a00:a000:1193::/64"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "v4-as-net6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "192.168.1.0/24"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "v4-as-pool6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2a00:8a00:a000:1193::/64", Pool6: danmtypes.IpPoolV6{Cidr: "192.168.1.0/24"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "invalid-pool6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2a00:8a00:a000:1193::/64", Pool6: danmtypes.IpPoolV6{Cidr: "2a00:8a00:a000:1193::/129"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "pool6-wo-net6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Pool6: danmtypes.IpPoolV6{Cidr: "2a00:8a00:a000:1193::/64"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "big-net6-without-pool6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2a00:8a00:a000:1193::/64"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "small-net6-without-pool6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2001:db8:85a3::8a2e:370:7334/120"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "no-space-for-v6-alloc"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Cidr: "37.0.0.0/9", Net6: "2001:db8:85a3::8a2e:370:7334/105"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "pool6-cidr-outside-net6"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2001:db8:85a3::8a2e:370:7334/110", Pool6: danmtypes.IpPoolV6{Cidr: "2001:db8:85a3::8a2e:370:7334/109"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "invalid-pool6-start"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2001:db8:85a3::8a2e:370:7334/108", Pool6: danmtypes.IpPoolV6{Cidr: "2001:db8:85a3::8a2e:370:7334/109", IpPool: danmtypes.IpPool{Start: "2001:db8:85a3::8a2e:370:734g"}}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "pool6-end-equals-start"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Net6: "2001:db8:85a3::8a2e:370:7334/108", Pool6: danmtypes.IpPoolV6{Cidr: "2001:db8:85a3::8a2e:370:7334/109", IpPool: danmtypes.IpPool{Start: "2001:db8:85a3::8a2e:370:7340", End: "2001:db8:85a3::8a2e:370:7340"}}}},
		},

		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "mtuOld", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 1200, Mtu: 9000}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "mtuOldZero", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 1200}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "mtuNew", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 1200, Mtu: 1500}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "mtuNewGiga", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 1200, Mtu: 9100}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "mtuNewLow", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 1200, Mtu: 1300}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cnet-vxlan"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "somethingWithHostDevice", NetworkID: "staticvx", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 5100}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnet-static-vxlan"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "somethingWithHostDevice", NetworkID: "staticvx", Options: danmtypes.DanmNetOption{Cidr: "37.0.0.0/9", Device: "ens4"}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-changed", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "other-bridge-nad"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-mtu", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad"}, Mtu: 1500}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-none", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-own-ns", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad", Namespace: "cniconf-test"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-own-ns-changed", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "other-bridge-nad", Namespace: "cniconf-test"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-missing-nad", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "missing-nad"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-foreign-ns", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad", Namespace: "foreign"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-foreign-only", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "foreign-only-nad", Namespace: "foreign"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-foreign-missing", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "missing-nad", Namespace: "foreign"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-invalid-ref", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "Bridge_NAD", Namespace: "cniconf-test"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconf-dynamic", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "macvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad"}}},
		},
	}
	valNads = []nadtypes.NetworkAttachmentDefinition{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "bridge-nad", Namespace: "cniconf-test"},
			Spec:       nadtypes.NetworkAttachmentDefinitionSpec{Config: `{"cniVersion":"0.3.1","type":"bridge","bridge":"mynet0"}`},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "other-bridge-nad", Namespace: "cniconf-test"},
			Spec:       nadtypes.NetworkAttachmentDefinitionSpec{Config: `{"cniVersion":"0.3.1","type":"bridge","bridge":"mynet1"}`},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "bridge-nad", Namespace: "foreign"},
			Spec:       nadtypes.NetworkAttachmentDefinitionSpec{Config: `{"cniVersion":"0.3.1","type":"bridge","bridge":"mynet0"}`},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "foreign-only-nad", Namespace: "foreign"},
			Spec:       nadtypes.NetworkAttachmentDefinitionSpec{Config: `{"cniVersion":"0.3.1","type":"bridge","bridge":"mynet0"}`},
		},
	}
)

var (
	neTypeAndAlloc = []admit.Patch{
		{Path: "/spec/NetworkType"},
		{Path: "/spec/Options/alloc"},
		{Path: "/spec/Options/allocation_pool"},
	}
	onlyNeType = []admit.Patch{
		{Path: "/spec/NetworkType"},
	}
	allocAndVlan = []admit.Patch{
		{Path: "/spec/Options/alloc"},
		{Path: "/spec/Options/vlan"},
	}
	allocAndVxlan = []admit.Patch{
		{Path: "/spec/Options/alloc"},
		{Path: "/spec/Options/vxlan"},
	}
	allocAndVxlanAndDevice = []admit.Patch{
		{Path: "/spec/Options/alloc"},
		{Path: "/spec/Options/vxlan"},
		{Path: "/spec/Options/host_device"},
	}
	onlyCniConfig = []admit.Patch{
		{Path: "/spec/Options/cniConfig"},
	}
	onlyNid = []admit.Patch{
		{Path: "/spec/NetworkID"},
	}
	deviceAndNidAndVxlan = []admit.Patch{
		{Path: "/spec/NetworkID"},
		{Path: "/spec/Options/host_device"},
		{Path: "/spec/Options/vxlan"},
	}
	v6Allocs = []admit.Patch{
		{Path: "/spec/Options/alloc6"},
		{Path: "/spec/Options/allocation_pool_v6"},
	}
	v6AllocsForTnet = []admit.Patch{
		{Path: "/spec/Options/host_device"},
		{Path: "/spec/Options/vxlan"},
		{Path: "/spec/Options/alloc6"},
		{Path: "/spec/Options/allocation_pool_v6"},
	}
	allocAndPoolAndVxlan = []admit.Patch{
		{Path: "/spec/Options/alloc"},
		{Path: "/spec/Options/allocation_pool"},
		{Path: "/spec/Options/vxlan"},
	}
)

var (
	oneDev = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"}, TypeMeta: meta_v1.TypeMeta{Kind: "TenantConfig"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens4", VniType: "vxlan", VniRange: "900-4999,5000", Alloc: utils.ExhaustedAllocFor5k},
			},
		},
	}
	oneDevPool = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"}, TypeMeta: meta_v1.TypeMeta{Kind: "TenantConfig"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "nokia.k8s.io/sriov_ens1f1", VniType: "vlan", VniRange: "900-4999,5000", Alloc: utils.ExhaustedAllocFor5k},
			},
		},
	}
	twoDevs = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"}, TypeMeta: meta_v1.TypeMeta{Kind: "TenantConfig"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens3", VniType: "vlan", VniRange: "900-4999,5000", Alloc: utils.AllocFor5k},
				{Name: "ens4", VniType: "vxlan", VniRange: "1000-4999,5000", Alloc: utils.AllocFor5k},
			},
		},
	}
	twoDevPools = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"}, TypeMeta: meta_v1.TypeMeta{Kind: "TenantConfig"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "nokia.k8s.io/sriov_ens1f0", VniType: "vlan", VniRange: "900-4999,5000", Alloc: utils.AllocFor5k},
				{Name: "nokia.k8s.io/sriov_ens1f1", VniType: "vxlan", VniRange: "1000-4999,5000", Alloc: utils.AllocFor5k},
			},
		},
	}
	randomDev = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"}, TypeMeta: meta_v1.TypeMeta{Kind: "TenantConfig"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens4", VniType: "vxlan", VniRange: "900-4999,5000", Alloc: utils.AllocFor5k},
			},
		},
	}
	nidMappings = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"}, TypeMeta: meta_v1.TypeMeta{Kind: "TenantConfig"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens4", VniType: "vxlan", VniRange: "900-4999,5000", Alloc: utils.AllocFor5k},
			},
			NetworkIds: map[string]string{
				"flannel": "flannel1234567",
				"ipvlan":  "ipvlan",
			},
		},
	}
)

var (
	errEp = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "error"},
		},
	}
	noMatchDnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "vni-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "TenantNetwork", NetworkName: "vniOld"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random2", Namespace: "vni-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "vniOl"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random3", Namespace: "vni-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "niOld"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random4", Namespace: "vni-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "vniold"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random5", Namespace: "sdm"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "vniOld"},
		},
	}
	matchDnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "vni-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "vniOld", Pod: "blurp"},
		},
	}
	matchCnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "ClusterNetwork", NetworkName: "vniOld", Pod: "blurp"},
		},
	}
	matchDnet2 = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "vni-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "vxlanOld", Pod: "blurp"},
		},
	}
	matchCnet2 = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "ClusterNetwork", NetworkName: "vxlanOld", Pod: "blurp"},
		},
	}
	mtuDnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "mtuOld", Pod: "blurp"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "mtuOldZero", Pod: "blurp"},
		},
	}
	mtuTnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "TenantNetwork", NetworkName: "mtuOld", Pod: "blurp"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "TenantNetwork", NetworkName: "mtuOldZero", Pod: "blurp"},
		},
	}
	cniconfDnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "cniconf", Pod: "blurp"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random2", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "cniconf-none", Pod: "blurp"},
		},
	}
	cniconfTnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "cniconf-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "TenantNetwork", NetworkName: "cniconf-own-ns", Pod: "blurp"},
		},
	}
	cniconfCnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "anywhere"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "ClusterNetwork", NetworkName: "cniconf-own-ns", Pod: "blurp"},
		},
	}
	mtuCnet = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "ClusterNetwork", NetworkName: "mtuOld", Pod: "blurp"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1", Namespace: "mtu-test"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "ClusterNetwork", NetworkName: "mtuOldZero", Pod: "blurp"},
		},
	}
)

func TestValidateNetwork(t *testing.T) {
	validator := admit.Validator{}
	for _, tc := range validateNetworkTcs {
		t.Run(tc.tcName, func(t *testing.T) {
			writerStub := httpstub.NewWriterStub()
			oldNet, _, shouldOldMalform := getNetForValidate(tc.oldNetName, valNets, tc.neType)
			newNet, _, shouldNewMalform := getNetForValidate(tc.newNetName, valNets, tc.neType)
			request, err := utils.CreateHttpRequest(oldNet, newNet, shouldOldMalform, shouldNewMalform, tc.opType, false)
			if err != nil {
				t.Errorf("Could not create test HTTP Request object, because:%v", err)
				return
			}
			testArtifacts := utils.TestArtifacts{TestNets: valNets, TestEps: tc.eps}
			if tc.tconf != nil {
				testArtifacts.TestTconfs = tc.tconf
			}
			testClient := stubs.NewClientSetStub(testArtifacts)
			validator.Client = testClient
			nadClient, err := newNadClient(nil)
			if err != nil {
				t.Errorf("Could not create test NetworkAttachmentDefinitions, because:%v", err)
				return
			}
			validator.NadClient = nadClient
			validator.ValidateNetwork(writerStub, request)
			err = webhook.ValidateHttpResponse(writerStub, tc.isErrorExpected, tc.expectedPatches)
			if err != nil {
				t.Errorf("Received HTTP Response did not match expectation, because:%v", err)
				return
			}
			var timesUpdateWasCalled int
			if testClient.DanmClient.TconfClient != nil {
				timesUpdateWasCalled = testClient.DanmClient.TconfClient.TimesUpdateWasCalled
			}
			if tc.timesUpdateShouldBeCalled != timesUpdateWasCalled {
				t.Errorf("%s", "TenantConfig should have been updated:"+strconv.Itoa(tc.timesUpdateShouldBeCalled)+" times, but it happened:"+strconv.Itoa(timesUpdateWasCalled)+" times instead")
			}
		})
	}
}

func TestValidateNetworkCniConfigAnnotation(t *testing.T) {
	validator := admit.Validator{}
	for _, tc := range cniConfigAnnotationTcs {
		t.Run(tc.tcName, func(t *testing.T) {
			writerStub := httpstub.NewWriterStub()
			oldNet, _, _ := getNetForValidate(tc.oldNetName, valNets, tc.neType)
			newNet, _, _ := getNetForValidate(tc.newNetName, valNets, tc.neType)
			request, err := utils.CreateHttpRequest(oldNet, newNet, false, false, tc.opType, tc.isDryRun)
			if err != nil {
				t.Errorf("Could not create test HTTP Request object, because:%v", err)
				return
			}
			testArtifacts := tc.existingNets
			testArtifacts.TestTconfs = nidMappings
			validator.Client = stubs.NewClientSetStub(testArtifacts)
			nadClient, err := newNadClient(tc.markedNads)
			if err != nil {
				t.Errorf("Could not create test NetworkAttachmentDefinitions, because:%v", err)
				return
			}
			validator.NadClient = nadClient
			validator.ValidateNetwork(writerStub, request)
			err = webhook.ValidateHttpResponse(writerStub, false, tc.expectedPatches)
			if err != nil {
				t.Errorf("Received HTTP Response did not match expectation, because:%v", err)
				return
			}
			err = validateNadMarks(nadClient, tc.expectedMarkedNads)
			if err != nil {
				t.Errorf("NetworkAttachmentDefinition annotations did not match expectation, because:%v", err)
			}
		})
	}
}

func newNadClient(markedNads []string) (*nadfake.Clientset, error) {
	nadClient := nadfake.NewSimpleClientset()
	for _, nad := range valNads {
		if slices.Contains(markedNads, nad.ObjectMeta.Name) && nad.ObjectMeta.Namespace == "cniconf-test" {
			nad.ObjectMeta.Annotations = map[string]string{netcontrol.NadCniConfigAnnotation: "true"}
		}
		_, err := nadClient.K8sCniCncfIoV1().NetworkAttachmentDefinitions(nad.ObjectMeta.Namespace).Create(context.TODO(), &nad, meta_v1.CreateOptions{})
		if err != nil {
			return nil, err
		}
	}
	return nadClient, nil
}

func validateNadMarks(nadClient *nadfake.Clientset, expectedMarkedNads []string) error {
	nads, err := nadClient.K8sCniCncfIoV1().NetworkAttachmentDefinitions("cniconf-test").List(context.TODO(), meta_v1.ListOptions{})
	if err != nil {
		return err
	}
	for _, nad := range nads.Items {
		_, isMarked := nad.ObjectMeta.Annotations[netcontrol.NadCniConfigAnnotation]
		if isMarked != slices.Contains(expectedMarkedNads, nad.ObjectMeta.Name) {
			return errors.New("NetworkAttachmentDefinition:" + nad.ObjectMeta.Name + " is marked:" + strconv.FormatBool(isMarked) + ", expected marked NADs:" + strings.Join(expectedMarkedNads, ","))
		}
	}
	return nil
}

func getNetForValidate(name string, nets []danmtypes.DanmNet, neType string) ([]byte, *danmtypes.DanmNet, bool) {
	dnet := utils.GetTestNet(name, nets)
	if dnet == nil {
		return nil, nil, false
	}
	var shouldItMalform bool
	if strings.HasPrefix(dnet.ObjectMeta.Name, "malform") {
		shouldItMalform = true
	}
	dnet.TypeMeta.Kind = neType
	dnetBinary, _ := json.Marshal(dnet)
	return dnetBinary, dnet, shouldItMalform
}
