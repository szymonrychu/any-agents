// Package v1alpha1 holds the configuration kinds of the service: Webhook,
// Schedule, RunPolicy and Repository. They carry configuration only; runs,
// deliveries and every other piece of state live in Postgres.
//
// The group below is the final API group of any-agents. scripts/rename.sh
// (for forks) rewrites it together with internal/brand, and a test pins that the two agree.
// +kubebuilder:object:generate=true
// +groupName=console.szymonrychu.github.io
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/szymonrychu/any-agents/internal/brand"
)

var (
	// GroupVersion is the group version of these kinds.
	GroupVersion = schema.GroupVersion{Group: brand.APIGroup, Version: "v1alpha1"}

	// SchemeBuilder collects the functions that add the kinds to a scheme.
	SchemeBuilder = runtime.NewSchemeBuilder(func(scheme *runtime.Scheme) error {
		metav1.AddToGroupVersion(scheme, GroupVersion)
		return nil
	})

	// AddToScheme adds the kinds of this group version to a scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)
