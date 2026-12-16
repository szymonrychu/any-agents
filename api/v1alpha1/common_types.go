package v1alpha1

import "time"

// Provider is the forge that sends webhooks or hosts a repository. A webhook
// may also be Generic, which a repository may not: each field lists its values.
type Provider string

const (
	ProviderGitHub Provider = "GitHub"
	ProviderGitLab Provider = "GitLab"
	// ProviderGeneric is a sender that is not a forge: any system that signs a JSON body.
	ProviderGeneric Provider = "Generic"
)

// ConditionReady is the condition type every kind reports. It describes the
// observed generation: true when the controller accepted the object as it is.
const ConditionReady = "Ready"

// Duration is a positive Go duration without sub-millisecond units, for
// example 30s, 5m or 24h. Days are not a unit: write 24h.
// +kubebuilder:validation:MaxLength=32
// +kubebuilder:validation:Pattern=`^([0-9]+(\.[0-9]+)?(ms|s|m|h))+$`
type Duration string

// Parse returns the length of the duration.
func (d Duration) Parse() (time.Duration, error) { return time.ParseDuration(string(d)) }

// SecretKeyReference names one key of a Secret in the namespace of the object
// that holds it. It never holds a value: the service reads the Secret when it
// needs the value and never copies it into status, logs or audit.
type SecretKeyReference struct {
	// Name is the name of the Secret.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`
	Name string `json:"name"`
	// Key is the key inside the Secret.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[-._a-zA-Z0-9]+$`
	Key string `json:"key"`
}

// PolicyReference names a RunPolicy in the namespace of the object that holds it.
type PolicyReference struct {
	// Name is the name of the RunPolicy.
	// +required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`
	Name string `json:"name"`
}
