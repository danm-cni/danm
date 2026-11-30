package admit_tests

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	danmtypes "github.com/danm-cni/danm/crd/apis/danm/v1"
	"github.com/danm-cni/danm/pkg/admit"
	"github.com/danm-cni/danm/pkg/datastructs"
	stubs "github.com/danm-cni/danm/test/stubs/danm"
	httpstub "github.com/danm-cni/danm/test/stubs/http"
	"github.com/danm-cni/danm/test/utils"
	"github.com/danm-cni/danm/test/utils/webhook"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

var deleteNetworkTcs = []struct {
	tcName                    string
	oldNetName                string
	tconf                     []danmtypes.TenantConfig
	eps                       []danmtypes.DanmEp
	isErrorExpected           bool
	shouldVniBeFreed          bool
	expectedPatches           []admit.Patch
	timesUpdateShouldBeCalled int
	isDryRun                  bool
	expectedRipDeletions      []ripDeletion
}{
	{"emptyRequest", "", nil, nil, true, false, nil, 0, false, nil},
	{"malformedOldObject", "malformed", nil, nil, true, false, nil, 0, false, nil},
	{"objectWithInvalidType", "invalid-type", nil, nil, false, false, nil, 0, false, nil},
	{"staticNetwork", "flannel", nil, nil, false, false, nil, 0, false, nil},
	{"vlanNoTenantConfig", "ipvlan", nil, nil, false, false, nil, 0, false, nil},
	{"missingInterFaceProfile", "ipvlan", delConf, nil, false, false, nil, 0, false, nil},
	{"missingDeviceProfile", "sriov", delConf, nil, false, false, nil, 0, false, nil},
	{"errorGettingTconf", "ipvlan", errConf, nil, true, true, nil, 0, false, nil},
	{"errorUpdatingTconf", "ipvlan", errUpdateConf, nil, true, true, nil, 1, false, nil},
	{"freeDevice", "ipvlan", validConf, nil, false, true, nil, 1, false, nil},
	{"freeDeviceStatic", "staticWithVni", validConf, nil, false, true, nil, 1, false, nil},
	{"freeDevicePool", "sriov", validConf, nil, false, true, nil, 1, false, nil},
	{"cannotDeleteDueToError", "ipvlan", validConf, errorEp, true, false, nil, 0, false, nil},
	{"cannotDeleteDueToConnectedPods", "ipvlan", validConf, existingPods, true, false, nil, 0, false, nil},
	{"noMatchingPods", "ipvlan", validConf, notMatchingPods, false, true, nil, 1, false, nil},
	{"ripsCleanedUpForTnet", "tnetWithRips", nil, nil, false, false, nil, 0, false, tnetRipDeletions},
	{"ripsCleanedUpInEveryNsForCnet", "cnetWithRips", nil, nil, false, false, nil, 0, false, cnetRipDeletions},
	{"dryRunDoesNotCleanUpTnetRips", "tnetWithRips", nil, nil, false, false, nil, 0, true, nil},
	{"dryRunDoesNotCleanUpCnetRips", "cnetWithRips", nil, nil, false, false, nil, 0, true, nil},
	{"dryRunDoesNotFreeVni", "ipvlan", validConf, nil, false, false, nil, 0, true, nil},
}

var deleteNetworkCniConfigTcs = []struct {
	tcName             string
	oldNetName         string
	isDryRun           bool
	existingNets       utils.TestArtifacts
	expectedMarkedNads []string
}{
	{"deleteUnmarksNadDnet", "cniconfDnet", false, utils.TestArtifacts{}, nil},
	{"deleteUnmarksNadTnet", "cniconfTnet", false, utils.TestArtifacts{}, nil},
	{"deleteUnmarksNadCnet", "cniconfCnet", false, utils.TestArtifacts{}, nil},
	{"deleteUnmarksNadReferencedFromOtherNamespace", "cniconfDnet", false, utils.TestArtifacts{TestNets: foreignRefDnets.TestNets[1:]}, nil},
	{"deleteKeepsMarkReferencedByOtherDnet", "cniconfDnet", false, otherRefDnets, []string{"bridge-nad"}},
	{"deleteKeepsMarkReferencedByOtherTnet", "cniconfCnet", false, utils.TestArtifacts{TestTnets: otherRefTnets.TestTnets}, []string{"bridge-nad"}},
	{"deleteKeepsMarkReferencedByOtherCnet", "cniconfTnet", false, utils.TestArtifacts{TestCnets: otherRefCnets.TestCnets}, []string{"bridge-nad"}},
	{"dryRunDeleteKeepsMark", "cniconfDnet", true, utils.TestArtifacts{}, []string{"bridge-nad"}},
	{"deleteWithMissingNad", "cniconfMissingNad", false, utils.TestArtifacts{}, []string{"bridge-nad"}},
}

var (
	delNets = []danmtypes.DanmNet{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "malformed"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "invalid-type"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "DanmNet"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "flannel"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "TenantNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "flannel", NetworkID: "flannel"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "ipvlan"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "TenantNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vlan: 500}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "sriov"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "TenantNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "sriov", NetworkID: "e2", Options: danmtypes.DanmNetOption{DevicePool: "nokia.k8s.io/sriov_ens1f1", Vlan: 500}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "staticWithVni"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "TenantNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "sthingWithDevice", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{Device: "ens4", Vxlan: 500}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tnetWithRips", Namespace: "rip-test"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "TenantNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg"},
			Status: danmtypes.DanmNetStatus{
				ReservedIPs: []danmtypes.NetRipStatus{
					{Namespace: "rip-test", Objects: []string{"rip1", "rip2"}},
				},
			},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cnetWithRips"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "ClusterNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "ipvlan", NetworkID: "nanomsg"},
			Status: danmtypes.DanmNetStatus{
				ReservedIPs: []danmtypes.NetRipStatus{
					{Namespace: "rip-test", Objects: []string{"rip1"}},
					{Namespace: "default", Objects: []string{"rip2"}},
					{Namespace: "sdm", Objects: []string{"rip3"}},
				},
			},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconfDnet", Namespace: "cniconf-test"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "DanmNet"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconfTnet", Namespace: "cniconf-test"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "TenantNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad", Namespace: "cniconf-test"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconfCnet"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "ClusterNetwork"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "bridge-nad", Namespace: "cniconf-test"}}},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "cniconfMissingNad", Namespace: "cniconf-test"},
			TypeMeta:   meta_v1.TypeMeta{Kind: "DanmNet"},
			Spec:       danmtypes.DanmNetSpec{NetworkType: "bridge", NetworkID: "nanomsg", Options: danmtypes.DanmNetOption{CniConfig: danmtypes.CniConfigRef{Name: "missing-nad"}}},
		},
	}
	delConf = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens6", VniType: "vxlan", VniRange: "1200-1300", Alloc: utils.ExhaustedAllocFor5k},
				{Name: "nokia.k8s.io/sriov_ens1f0", VniType: "vlan", VniRange: "1500-1550", Alloc: utils.ExhaustedAllocFor5k}},
		},
	}
	errConf = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "error"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens4", VniType: "vlan", VniRange: "1200-1300", Alloc: utils.ExhaustedAllocFor5k},
				{Name: "nokia.k8s.io/sriov_ens1f0", VniType: "vlan", VniRange: "1500-1550", Alloc: utils.ExhaustedAllocFor5k}},
		},
	}
	errUpdateConf = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "errorupdate"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens4", VniType: "vlan", VniRange: "1200-1300", Alloc: utils.ExhaustedAllocFor5k},
				{Name: "nokia.k8s.io/sriov_ens1f0", VniType: "vlan", VniRange: "1500-1550", Alloc: utils.ExhaustedAllocFor5k}},
		},
	}
	validConf = []danmtypes.TenantConfig{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "tconf"},
			HostDevices: []danmtypes.IfaceProfile{
				{Name: "ens4", VniType: "vxlan", VniRange: "400-500", Alloc: utils.ExhaustedAllocFor5k},
				{Name: "ens4", VniType: "vlan", VniRange: "400-500", Alloc: utils.ExhaustedAllocFor5k},
				{Name: "nokia.k8s.io/sriov_ens1f0", VniType: "vlan", VniRange: "500-600", Alloc: utils.ExhaustedAllocFor5k},
				{Name: "nokia.k8s.io/sriov_ens1f1", VniType: "vlan", VniRange: "500-600", Alloc: utils.ExhaustedAllocFor5k}},
		},
	}
)

var (
	errorEp = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "error"},
		},
	}
	existingPods = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "ClusterNetwork", NetworkName: "management"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random2"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "TenantNetwork", NetworkName: "ipvlan", Pod: "blurp"},
		},
	}
	notMatchingPods = []danmtypes.DanmEp{
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random1"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "ClusterNetwork", NetworkName: "ipvlan"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random2"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "ipvlan"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random3"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "TenantNetwork", NetworkName: "ipvla"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random4"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "pvlan"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random5"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "DanmNet", NetworkName: "ipVlan"},
		},
		{
			ObjectMeta: meta_v1.ObjectMeta{Name: "random6", Namespace: "sdm"},
			Spec:       danmtypes.DanmEpSpec{ApiType: "TenantNetwork", NetworkName: "ipvlan"},
		},
	}
)

type ripDeletion struct {
	namespace string
	labels    labels.Set
}

var (
	tnetRipDeletions = []ripDeletion{
		{"rip-test", labels.Set{datastructs.NetworkNameLabel: "tnetWithRips", datastructs.NetworkTypeLabel: "TenantNetwork"}},
	}
	cnetRipDeletions = []ripDeletion{
		{"rip-test", labels.Set{datastructs.NetworkNameLabel: "cnetWithRips", datastructs.NetworkTypeLabel: "ClusterNetwork"}},
		{"default", labels.Set{datastructs.NetworkNameLabel: "cnetWithRips", datastructs.NetworkTypeLabel: "ClusterNetwork"}},
		{"sdm", labels.Set{datastructs.NetworkNameLabel: "cnetWithRips", datastructs.NetworkTypeLabel: "ClusterNetwork"}},
	}
)

func TestDeleteNetwork(t *testing.T) {
	validator := admit.Validator{}
	for _, tc := range deleteNetworkTcs {
		t.Run(tc.tcName, func(t *testing.T) {
			defer resetTconf(tc.tconf)
			writerStub := httpstub.NewWriterStub()
			oldNet, dnet, shouldOldMalform := getTestNet(tc.oldNetName, delNets)
			request, err := utils.CreateHttpRequest(oldNet, nil, shouldOldMalform, false, "", tc.isDryRun)
			if err != nil {
				t.Errorf("Could not create test HTTP Request object, because:%v", err)
				return
			}
			testArtifacts := utils.TestArtifacts{TestNets: delNets, TestEps: tc.eps}
			if tc.shouldVniBeFreed {
				testArtifacts.ReservedVnis = createVniReservation(dnet, false)
			} else {
				testArtifacts.ReservedVnis = createVniReservation(dnet, true)
			}
			if tc.tconf != nil {
				testArtifacts.TestTconfs = tc.tconf
			}
			testClient := stubs.NewClientSetStub(testArtifacts)
			validator.Client = testClient
			validator.DeleteNetwork(writerStub, request)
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
			err = validateRipDeletions(tc.expectedRipDeletions, testClient.DanmClient.RipClient)
			if err != nil {
				t.Errorf("ReservedIP cleanup did not match expectation, because:%v", err)
			}
		})
	}
}

func TestDeleteNetworkCniConfigAnnotation(t *testing.T) {
	validator := admit.Validator{}
	for _, tc := range deleteNetworkCniConfigTcs {
		t.Run(tc.tcName, func(t *testing.T) {
			writerStub := httpstub.NewWriterStub()
			oldNet, _, _ := getTestNet(tc.oldNetName, delNets)
			request, err := utils.CreateHttpRequest(oldNet, nil, false, false, "", tc.isDryRun)
			if err != nil {
				t.Errorf("Could not create test HTTP Request object, because:%v", err)
				return
			}
			validator.Client = stubs.NewClientSetStub(tc.existingNets)
			nadClient, err := newNadClient([]string{"bridge-nad"})
			if err != nil {
				t.Errorf("Could not create test NetworkAttachmentDefinitions, because:%v", err)
				return
			}
			validator.NadClient = nadClient
			validator.DeleteNetwork(writerStub, request)
			err = webhook.ValidateHttpResponse(writerStub, false, nil)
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

func validateRipDeletions(expectedDeletions []ripDeletion, ripClient *stubs.RipClientStub) error {
	var deletedNamespaces, deletedSelectors []string
	if ripClient != nil {
		deletedNamespaces = ripClient.DeletedNamespaces
		deletedSelectors = ripClient.DeletedSelectors
	}
	if len(expectedDeletions) != len(deletedSelectors) {
		return errors.New("DeleteCollection was called " + strconv.Itoa(len(deletedSelectors)) + " times with selectors:" + strings.Join(deletedSelectors, " | ") + " instead of the expected " + strconv.Itoa(len(expectedDeletions)) + " times")
	}
	//Cleanup is expected to follow the order of the namespaces listed in the network's status
	for index, expectedDeletion := range expectedDeletions {
		if expectedDeletion.namespace != deletedNamespaces[index] {
			return errors.New("ReservedIPs were deleted from namespace:" + deletedNamespaces[index] + " instead of the expected:" + expectedDeletion.namespace)
		}
		if expectedDeletion.labels.String() != deletedSelectors[index] {
			return errors.New("ReservedIPs were deleted with selector:" + deletedSelectors[index] + " instead of the expected:" + expectedDeletion.labels.String())
		}
	}
	return nil
}

func getTestNet(name string, nets []danmtypes.DanmNet) ([]byte, *danmtypes.DanmNet, bool) {
	dnet := utils.GetTestNet(name, nets)
	if dnet == nil {
		return nil, nil, false
	}
	var shouldItMalform bool
	if strings.HasPrefix(dnet.ObjectMeta.Name, "malform") {
		shouldItMalform = true
	}
	dnetBinary, _ := json.Marshal(dnet)
	return dnetBinary, dnet, shouldItMalform
}

func createVniReservation(dnet *danmtypes.DanmNet, shouldBeReserved bool) []utils.ReservedVnisList {
	if dnet == nil {
		return nil
	}
	vni := dnet.Spec.Options.Vlan
	vniType := "vlan"
	if vni == 0 {
		vni = dnet.Spec.Options.Vxlan
		vniType = "vxlan"
	}
	ifaceName := dnet.Spec.Options.Device
	if ifaceName == "" {
		ifaceName = dnet.Spec.Options.DevicePool
	}
	return utils.CreateExpectedVniAllocationsList(vni, vniType, ifaceName, shouldBeReserved)
}

func resetTconf(tconf []danmtypes.TenantConfig) {
	if tconf == nil {
		return
	}
	for index := range tconf[0].HostDevices {
		tconf[0].HostDevices[index].Alloc = utils.ExhaustedAllocFor5k
	}
}
