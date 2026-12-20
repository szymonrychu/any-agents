package controllers

import (
	"context"
	"errors"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/ops"
)

func (c *Controllers) Repositories(ctx context.Context) ([]v1alpha1.Repository, error) {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	if c.informers["repositories"] == nil || c.WaitSynced(ctx) != nil {
		return nil, errors.New("controllers: the repositories are not known yet")
	}
	var served []v1alpha1.Repository
	for _, r := range all[v1alpha1.Repository](c, "repositories") {
		if c.projectProblem(r) == "" {
			served = append(served, r)
		}
	}
	return served, nil
}

func (c *Controllers) Secret(ctx context.Context, namespace string, ref v1alpha1.SecretKeyReference) (string, error) {
	list, err := c.Repositories(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range list {
		s := r.Spec
		if namespace == c.Namespace && (s.ReadCredentialRef != nil && *s.ReadCredentialRef == ref || s.WriteCredentialRef != nil && *s.WriteCredentialRef == ref) {
			v, stale, err := c.secrets.Get(ctx, ref.Name, ref.Key)
			if err == nil && stale {
				err = errors.New("controllers: the secret cannot be read now")
			}
			if errors.Is(err, errSecretMissing) || errors.Is(err, errSecretNotReadable) {
				err = ops.NotFound("the secret is missing or not readable")
			}
			if err != nil {
				return "", err
			}
			return string(v), nil
		}
	}
	return "", errors.New("controllers: no Repository names this secret")
}
