package admit

import (
	"context"
	"errors"

	danmtypes "github.com/danm-cni/danm/crd/apis/danm/v1"
	danmclientset "github.com/danm-cni/danm/crd/client/clientset/versioned"
	nadclientset "github.com/danm-cni/danm/crd/client/nad/clientset/versioned"
	"github.com/danm-cni/danm/pkg/cnidel"
	"github.com/danm-cni/danm/pkg/netcontrol"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
)

func syncCniConfigAnnotations(danmClient danmclientset.Interface, nadClient nadclientset.Interface, oldManifest, newManifest *danmtypes.DanmNet, namespace string) error {
	newRef, isNewRefSet := resolveNetCniConfigRef(newManifest, namespace)
	if isNewRefSet {
		err := setCniConfigAnnotation(nadClient, newRef, true)
		if err != nil {
			return err
		}
	}
	oldRef, isOldRefSet := resolveNetCniConfigRef(oldManifest, namespace)
	if !isOldRefSet || (isNewRefSet && oldRef == newRef) {
		return nil
	}
	return releaseCniConfigRef(danmClient, nadClient, oldManifest, namespace)
}

func releaseCniConfigRef(danmClient danmclientset.Interface, nadClient nadclientset.Interface, dnet *danmtypes.DanmNet, namespace string) error {
	ref, isRefSet := resolveNetCniConfigRef(dnet, namespace)
	if !isRefSet {
		return nil
	}
	isReferenced, err := isNadReferencedByOthers(danmClient, ref, dnet.TypeMeta.Kind, namespace, dnet.ObjectMeta.Name)
	if err != nil || isReferenced {
		return err
	}
	return setCniConfigAnnotation(nadClient, ref, false)
}

func resolveNetCniConfigRef(dnet *danmtypes.DanmNet, namespace string) (danmtypes.CniConfigRef, bool) {
	if dnet == nil || dnet.Spec.Options.CniConfig == (danmtypes.CniConfigRef{}) {
		return danmtypes.CniConfigRef{}, false
	}
	if dnet.TypeMeta.Kind == netcontrol.ClusterNetworkKind {
		namespace = ""
	}
	ref, err := cnidel.ResolveCniConfigRef(dnet.Spec.Options.CniConfig, namespace)
	if err != nil {
		return danmtypes.CniConfigRef{}, false
	}
	return ref, true
}

func isNadReferencedByOthers(danmClient danmclientset.Interface, nadRef danmtypes.CniConfigRef, kind, namespace, name string) (bool, error) {
	var networks []*danmtypes.DanmNet
	dnets, err := danmClient.DanmV1().DanmNets("").List(context.TODO(), meta_v1.ListOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return false, errors.New("cannot list DanmNets because:" + err.Error())
	}
	if err == nil && dnets != nil {
		for i := range dnets.Items {
			dnets.Items[i].TypeMeta.Kind = netcontrol.DanmNetKind
			networks = append(networks, &dnets.Items[i])
		}
	}
	tnets, err := danmClient.DanmV1().TenantNetworks("").List(context.TODO(), meta_v1.ListOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return false, errors.New("cannot list TenantNetworks because:" + err.Error())
	}
	if err == nil && tnets != nil {
		for i := range tnets.Items {
			networks = append(networks, netcontrol.ConvertTnetToDnet(&tnets.Items[i]))
		}
	}
	cnets, err := danmClient.DanmV1().ClusterNetworks().List(context.TODO(), meta_v1.ListOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return false, errors.New("cannot list ClusterNetworks because:" + err.Error())
	}
	if err == nil && cnets != nil {
		for i := range cnets.Items {
			networks = append(networks, netcontrol.ConvertCnetToDnet(&cnets.Items[i]))
		}
	}
	for _, network := range networks {
		if network.TypeMeta.Kind == kind && network.ObjectMeta.Name == name &&
			(kind == netcontrol.ClusterNetworkKind || network.ObjectMeta.Namespace == namespace) {
			continue
		}
		ref, isRefSet := resolveNetCniConfigRef(network, network.ObjectMeta.Namespace)
		if isRefSet && ref == nadRef {
			return true, nil
		}
	}
	return false, nil
}

func setCniConfigAnnotation(nadClient nadclientset.Interface, ref danmtypes.CniConfigRef, isMarked bool) error {
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		nad, err := nadClient.K8sCniCncfIoV1().NetworkAttachmentDefinitions(ref.Namespace).Get(context.TODO(), ref.Name, meta_v1.GetOptions{})
		if err != nil {
			if !isMarked && apierrors.IsNotFound(err) {
				return nil
			}
			return err
		}
		_, isAnnotated := nad.ObjectMeta.Annotations[netcontrol.NadCniConfigAnnotation]
		if isAnnotated == isMarked {
			return nil
		}
		if isMarked {
			if nad.ObjectMeta.Annotations == nil {
				nad.ObjectMeta.Annotations = make(map[string]string)
			}
			nad.ObjectMeta.Annotations[netcontrol.NadCniConfigAnnotation] = "true"
		} else {
			delete(nad.ObjectMeta.Annotations, netcontrol.NadCniConfigAnnotation)
		}
		_, err = nadClient.K8sCniCncfIoV1().NetworkAttachmentDefinitions(ref.Namespace).Update(context.TODO(), nad, meta_v1.UpdateOptions{})
		return err
	})
	if err != nil {
		return errors.New("could not update the " + netcontrol.NadCniConfigAnnotation + " annotation of NetworkAttachmentDefinition:" + ref.Namespace + "/" + ref.Name + " because:" + err.Error())
	}
	return nil
}
