package controllers

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var (
	errSecretMissing     = errors.New("secret or key not found")
	errSecretNotReadable = errors.New("secret is not readable")
)

// secretReader reads keys of Secrets of one namespace, the own one, with get. Nothing else: there
// is no list or watch of Secrets, and a value is kept only for ttl so that a flood of deliveries
// to a known hook does not become a flood of requests to the API server. When a read fails without an
// answer about the Secret, the last value stays in use.
type secretReader struct {
	secrets dynamic.ResourceInterface
	ttl     time.Duration

	mu    sync.Mutex
	cache map[string]cachedSecret
}

type cachedSecret struct {
	data  map[string][]byte
	at    time.Time
	stale bool
}

func newSecretReader(dyn dynamic.Interface, namespace string, ttl time.Duration) *secretReader {
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	return &secretReader{secrets: dyn.Resource(gvr).Namespace(namespace), ttl: ttl, cache: map[string]cachedSecret{}}
}

// Get returns the value of a key and whether it is the last known one because the latest read got no
// answer. It returns errSecretMissing for a Secret or key that is not there.
func (r *secretReader) Get(ctx context.Context, name, key string) ([]byte, bool, error) {
	r.mu.Lock()
	c, ok := r.cache[name]
	r.mu.Unlock()
	if !ok || time.Since(c.at) >= r.ttl {
		o, err := r.secrets.Get(ctx, name, metav1.GetOptions{})
		switch {
		case apierrors.IsNotFound(err):
			r.drop(name)
			return nil, false, errSecretMissing
		case apierrors.IsForbidden(err):
			r.drop(name)
			return nil, false, errSecretNotReadable
		case err != nil && !ok:
			return nil, false, err
		case err == nil:
			c.data, c.stale = decode(o), false
		default:
			c.stale = true
		}
		c.at = time.Now()
		r.mu.Lock()
		r.cache[name] = c
		r.mu.Unlock()
	}
	v, ok := c.data[key]
	if !ok {
		return nil, false, fmt.Errorf("%w: key %q", errSecretMissing, key)
	}
	return v, c.stale, nil
}

func (r *secretReader) drop(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.cache, name)
}

func decode(o *unstructured.Unstructured) map[string][]byte {
	out := map[string][]byte{}
	data, _, _ := unstructured.NestedMap(o.Object, "data")
	for k, v := range data {
		if s, ok := v.(string); ok {
			if b, err := base64.StdEncoding.DecodeString(s); err == nil {
				out[k] = b
			}
		}
	}
	return out
}
