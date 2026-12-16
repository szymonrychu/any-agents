package controllers

import (
	"context"
	"log/slog"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

const lookupTimeout = 5 * time.Second

// Webhook returns a Webhook of the cache.
func (c *Controllers) Webhook(name string) (v1alpha1.Webhook, bool) {
	return object[v1alpha1.Webhook](c, "webhooks", name)
}

// Schedules returns the Schedules of the cache.
func (c *Controllers) Schedules() []v1alpha1.Schedule { return all[v1alpha1.Schedule](c, "schedules") }

// Schedule returns a Schedule of the cache.
func (c *Controllers) Schedule(name string) (v1alpha1.Schedule, bool) {
	return object[v1alpha1.Schedule](c, "schedules", name)
}

// RunPolicy returns a RunPolicy of the cache.
func (c *Controllers) RunPolicy(name string) (v1alpha1.RunPolicy, bool) {
	return object[v1alpha1.RunPolicy](c, "runpolicies", name)
}

var _ webhook.Source = (*Controllers)(nil)

// Lookup finds the enabled, valid hook that serves /hooks/{name}, with its shared secret read
// from the Secret it names, in the own namespace, with get. A hook that is disabled, does not
// validate or has no usable secret is not served: the handler then answers it like an unknown
// one.
func (c *Controllers) Lookup(name string) (webhook.Hook, bool) {
	w, ok := c.Webhook(name)
	if !ok || (w.Spec.Enabled != nil && !*w.Spec.Enabled) {
		return webhook.Hook{}, false
	}
	if err := webhook.Validate(w.Spec); err != nil {
		c.Log.Warn("webhook is not served", "webhook", name, "reason", "the spec does not validate")
		return webhook.Hook{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	secret, err := c.secrets.Get(ctx, w.Spec.Signature.SecretRef.Name, w.Spec.Signature.SecretRef.Key)
	if err != nil || len(secret) < webhook.SecretMinLength {
		c.Log.Log(ctx, slog.LevelWarn, "webhook is not served", "webhook", name, "reason", "its secret is missing, not readable or too short")
		return webhook.Hook{}, false
	}
	return webhook.Hook{Webhook: w, Secret: secret}, true
}
