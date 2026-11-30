package admit

import (
	"context"
	"errors"
	"net/http"

	"github.com/danm-cni/danm/pkg/confman"
	"github.com/danm-cni/danm/pkg/danmep"
	"github.com/danm-cni/danm/pkg/datastructs"
	"k8s.io/api/admission/v1beta1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

func (validator *Validator) DeleteNetwork(responseWriter http.ResponseWriter, request *http.Request) {
	admissionReview, err := DecodeAdmissionReview(request)
	if err != nil {
		SendErroneousAdmissionResponse(responseWriter, admissionReview.Request, err)
		return
	}
	oldManifest, err := getNetworkManifest(admissionReview.Request.OldObject.Raw)
	if err != nil {
		SendErroneousAdmissionResponse(responseWriter, admissionReview.Request, err)
		return
	}
	isAnyPodConnectedToNetwork, connectedEp, err := danmep.ArePodsConnectedToNetwork(validator.Client, oldManifest)
	if err != nil {
		SendErroneousAdmissionResponse(responseWriter, admissionReview.Request,
			errors.New("Network cannot be deleted because there is no way to tell if Pods are still using it due to:"+err.Error()))
		return
	}
	if isAnyPodConnectedToNetwork {
		SendErroneousAdmissionResponse(responseWriter, admissionReview.Request,
			errors.New("Network cannot be deleted because there are Pods still connected to it e.g. Pod:"+connectedEp.Spec.Pod+" in namespace:"+connectedEp.ObjectMeta.Namespace))
		return
	}
	//A dry run DELETE does not remove the network, so neither its VNI, nor its ReservedIPs shall be freed-up
	isDryRun := admissionReview.Request.DryRun != nil && *admissionReview.Request.DryRun
	if !isDryRun && oldManifest.TypeMeta.Kind == "TenantNetwork" &&
		(oldManifest.Spec.Options.Vlan != 0 || oldManifest.Spec.Options.Vxlan != 0) {
		tconf, err := confman.GetTenantConfig(validator.Client)
		if !apierrors.IsNotFound(err) {
			if err != nil {
				SendErroneousAdmissionResponse(responseWriter, admissionReview.Request,
					errors.New("The network's VNI could not be freed, because:"+err.Error()))
				return
			}
			err = confman.Free(validator.Client, tconf, oldManifest)
			if err != nil {
				SendErroneousAdmissionResponse(responseWriter, admissionReview.Request,
					errors.New("The network's VNI could not be freed, because:"+err.Error()))
				return
			}
		}
	}
	if !isDryRun {
		err = releaseCniConfigRef(validator.Client, validator.NadClient, oldManifest, admissionReview.Request.Namespace)
		if err != nil {
			SendErroneousAdmissionResponse(responseWriter, admissionReview.Request, err)
			return
		}
	}
	responseAdmissionReview := v1beta1.AdmissionReview{
		Response: CreateReviewResponseFromPatches(nil),
	}
	responseAdmissionReview.Response.UID = admissionReview.Request.UID
	SendAdmissionResponse(responseWriter, responseAdmissionReview)
	if !isDryRun && len(oldManifest.Status.ReservedIPs) != 0 {
		for _, rip := range oldManifest.Status.ReservedIPs {
			labelSelectorListOpt := meta_v1.ListOptions{LabelSelector: labels.Set{
				datastructs.NetworkNameLabel: oldManifest.Name,
				datastructs.NetworkTypeLabel: oldManifest.Kind,
			}.String()}
			validator.Client.DanmV1().ReservedIPs(rip.Namespace).DeleteCollection(context.TODO(),
				meta_v1.DeleteOptions{}, labelSelectorListOpt)
		}
	}
}
