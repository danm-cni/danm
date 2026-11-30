package danm

import (
	"context"
	"errors"
	"strings"

	danmtypes "github.com/danm-cni/danm/crd/apis/danm/v1"
	"github.com/danm-cni/danm/pkg/datastructs"
	"github.com/danm-cni/danm/test/utils"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	types "k8s.io/apimachinery/pkg/types"
	watch "k8s.io/apimachinery/pkg/watch"
)

type CnetClientStub struct {
	TestCnets            []danmtypes.ClusterNetwork
	ReservedIpsList      []utils.ReservedIpsList
	Statuses             map[string]danmtypes.DanmNetStatus
	TimesUpdateWasCalled int
	UpdateStatusCalled   int
}

func newCnetClientStub(nets []danmtypes.ClusterNetwork, ips []utils.ReservedIpsList) *CnetClientStub {
	return &CnetClientStub{TestCnets: nets, ReservedIpsList: ips}
}

func (cnetClient *CnetClientStub) Create(ctx context.Context, obj *danmtypes.ClusterNetwork, opts meta_v1.CreateOptions) (*danmtypes.ClusterNetwork, error) {
	return nil, nil
}

func (cnetClient *CnetClientStub) Update(ctx context.Context, obj *danmtypes.ClusterNetwork, opts meta_v1.UpdateOptions) (*danmtypes.ClusterNetwork, error) {
	cnetClient.TimesUpdateWasCalled++
	err := ValidateIpReservations(obj.Spec, cnetClient.ReservedIpsList)
	if err != nil {
		return nil, err
	}
	netIndex := -1
	for index, net := range cnetClient.TestCnets {
		if net.ObjectMeta.Name == obj.ObjectMeta.Name {
			netIndex = index
		}
	}
	if strings.Contains(obj.Spec.NetworkID, "conflict") && obj.ObjectMeta.ResourceVersion != magicVersion {
		if netIndex != -1 {
			cnetClient.TestCnets[netIndex].ObjectMeta.ResourceVersion = magicVersion
		}
		return nil, errors.New(datastructs.OptimisticLockErrorMsg)
	}
	if strings.Contains(obj.Spec.NetworkID, "error") {
		return nil, errors.New("fatal error, don't retry")
	}
	if netIndex != -1 {
		cnetClient.TestCnets[netIndex] = *obj
	}
	return obj, nil
}

func (cnetClient *CnetClientStub) UpdateStatus(ctx context.Context, clusterNetwork *danmtypes.ClusterNetwork, opts meta_v1.UpdateOptions) (*danmtypes.ClusterNetwork, error) {
	if cnetClient.Statuses == nil {
		cnetClient.Statuses = make(map[string]danmtypes.DanmNetStatus)
	}
	cnetClient.Statuses[clusterNetwork.Name] = clusterNetwork.Status
	cnetClient.UpdateStatusCalled++
	return clusterNetwork, nil
}

func (cnetClient *CnetClientStub) Delete(ctx context.Context, name string, options meta_v1.DeleteOptions) error {
	return nil
}

func (cnetClient *CnetClientStub) DeleteCollection(ctx context.Context, options meta_v1.DeleteOptions, listOptions meta_v1.ListOptions) error {
	return nil
}

func (cnetClient *CnetClientStub) Get(ctx context.Context, netName string, options meta_v1.GetOptions) (*danmtypes.ClusterNetwork, error) {
	if strings.Contains(netName, "error") {
		return nil, errors.New("fatal error, don't retry")
	}
	for _, testNet := range cnetClient.TestCnets {
		if testNet.ObjectMeta.Name == netName {
			return testNet.DeepCopy(), nil
		}
	}
	return nil, apierrors.NewNotFound(danmtypes.SchemeGroupVersion.WithResource("clusternetworks").GroupResource(), netName)
}

func (cnetClient *CnetClientStub) Watch(ctx context.Context, opts meta_v1.ListOptions) (watch.Interface, error) {
	watch := watch.NewEmptyWatch()
	return watch, nil
}

func (cnetClient *CnetClientStub) List(ctx context.Context, opts meta_v1.ListOptions) (*danmtypes.ClusterNetworkList, error) {
	return &danmtypes.ClusterNetworkList{Items: cnetClient.TestCnets}, nil
}

func (cnetClient *CnetClientStub) Patch(ctx context.Context, name string, pt types.PatchType, data []byte, opts meta_v1.PatchOptions, subresources ...string) (result *danmtypes.ClusterNetwork, err error) {
	return nil, nil
}
