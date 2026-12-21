package controllers

import (
	"context"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/brand"
)

// ChannelFinalizer holds a MessageChannel until its channel is archived.
const ChannelFinalizer = brand.APIGroup + "/archive-channel"

// ChannelSync makes any-messages match a MessageChannel. Sync returns the status the object should
// have (its conditions, created and members) and an error when the call should be tried again; the
// status it returns with an error is written too.
type ChannelSync interface {
	Sync(ctx context.Context, ch v1alpha1.MessageChannel) (v1alpha1.MessageChannelStatus, error)
	Archive(ctx context.Context, ch v1alpha1.MessageChannel) error
}

// syncChannel reconciles one MessageChannel. Only the leading replica calls any-messages or writes.
func (c *Controllers) syncChannel(ctx context.Context, key string) error {
	raw, exists, err := c.informers["messagechannels"].GetStore().GetByKey(key)
	if err != nil || !exists {
		return err
	}
	cached, ok := raw.(*unstructured.Unstructured)
	if !ok || (c.Leads != nil && !c.Leads()) {
		return nil
	}
	o := cached.DeepCopy()
	ch, err := convert[v1alpha1.MessageChannel](o)
	if err != nil {
		return c.write(ctx, "messagechannels", o, []metav1.Condition{ready(metav1.ConditionFalse, ReasonInvalidSpec, "the object cannot be read: "+err.Error())})
	}
	if o.GetDeletionTimestamp() != nil {
		return c.finalizeChannel(ctx, o, ch)
	}
	if !slices.Contains(o.GetFinalizers(), ChannelFinalizer) {
		o.SetFinalizers(append(o.GetFinalizers(), ChannelFinalizer))
		if o, err = c.Dyn.Resource(c.gvr("messagechannels")).Namespace(c.Namespace).Update(ctx, o, metav1.UpdateOptions{}); err != nil {
			return err
		}
	}
	st, syncErr := c.Channels.Sync(ctx, ch)
	if len(st.Conditions) > 0 {
		if err := c.writeChannelStatus(ctx, o, ch.Status, st); err != nil {
			return err
		}
	}
	return syncErr
}

func (c *Controllers) finalizeChannel(ctx context.Context, o *unstructured.Unstructured, ch v1alpha1.MessageChannel) error {
	if !slices.Contains(o.GetFinalizers(), ChannelFinalizer) {
		return nil
	}
	if ch.Status.Created {
		if err := c.Channels.Archive(ctx, ch); err != nil {
			return err
		}
	}
	o.SetFinalizers(slices.DeleteFunc(o.GetFinalizers(), func(f string) bool { return f == ChannelFinalizer }))
	_, err := c.Dyn.Resource(c.gvr("messagechannels")).Namespace(c.Namespace).Update(ctx, o, metav1.UpdateOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// writeChannelStatus stores the wanted status unless the object already says the same.
func (c *Controllers) writeChannelStatus(ctx context.Context, o *unstructured.Unstructured, old, wanted v1alpha1.MessageChannelStatus) error {
	merged := append([]metav1.Condition(nil), old.Conditions...)
	for _, w := range wanted.Conditions {
		w.ObservedGeneration = o.GetGeneration()
		meta.SetStatusCondition(&merged, w)
	}
	if old.ObservedGeneration == o.GetGeneration() && old.Created == wanted.Created && slices.Equal(old.Members, wanted.Members) && sameConditions(old.Conditions, merged) {
		return nil
	}
	wanted.ObservedGeneration, wanted.Conditions = o.GetGeneration(), merged
	status, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&wanted)
	if err != nil {
		return err
	}
	if err := unstructured.SetNestedMap(o.Object, status, "status"); err != nil {
		return err
	}
	_, err = c.Dyn.Resource(c.gvr("messagechannels")).Namespace(c.Namespace).UpdateStatus(ctx, o, metav1.UpdateOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// ReportSink is the Ready MessageChannel that takes the run reports of a project (the first by name):
// its tenant and name, the qualified agents that are its members and whether it is open.
func (c *Controllers) ReportSink(project string) (tenant, channel string, memberAgents []string, open, ok bool) {
	if c.informers["messagechannels"] == nil {
		return "", "", nil, false, false
	}
	var best *v1alpha1.MessageChannel
	chans := all[v1alpha1.MessageChannel](c, "messagechannels")
	for i, ch := range chans {
		listed := ch.Spec.RunReports != nil && slices.Contains(ch.Spec.RunReports.Projects, v1alpha1.ProjectName(project))
		isReady := meta.IsStatusConditionTrue(ch.Status.Conditions, v1alpha1.ConditionReady)
		if listed && isReady && ch.Status.ObservedGeneration == ch.Generation && (best == nil || ch.Name < best.Name) {
			best = &chans[i]
		}
	}
	if best == nil {
		return "", "", nil, false, false
	}
	for _, m := range best.Spec.Members {
		memberAgents = append(memberAgents, c.AgentNamespace+"/"+m.Agent)
	}
	return string(best.Spec.Project), best.Name, memberAgents, !best.Spec.MembersOnly, true
}
