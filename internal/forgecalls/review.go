package forgecalls

import (
	"context"
	"slices"

	authv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// Audience is the audience of the tokens of the callers.
const Audience = brand.Name + "-forge"

type kubeReviewer struct {
	c        kubernetes.Interface
	audience string
}

// NewKubeReviewer checks tokens of the audience with TokenReview of the cluster.
func NewKubeReviewer(rc *rest.Config, audience string) (Reviewer, error) {
	c, err := kubernetes.NewForConfig(rc)
	if err != nil {
		return nil, err
	}
	return kubeReviewer{c, audience}, nil
}

func (k kubeReviewer) Review(ctx context.Context, token string) (string, error) {
	res, err := k.c.AuthenticationV1().TokenReviews().Create(ctx, &authv1.TokenReview{Spec: authv1.TokenReviewSpec{Token: token, Audiences: []string{k.audience}}}, metav1.CreateOptions{})
	if err != nil {
		return "", ops.Unavailable("the cluster cannot review the token")
	}
	if !res.Status.Authenticated || res.Status.Error != "" || !slices.Contains(res.Status.Audiences, k.audience) {
		return "", ops.Unauthenticated("the token is not valid for this operation")
	}
	return res.Status.User.Username, nil
}
