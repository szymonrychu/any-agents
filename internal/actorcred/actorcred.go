// Package actorcred carries the credential an actor used for its own call, for
// the length of that call. The Matrix connector checks that credential itself,
// so the console passes it on and nothing else uses it.
//
// A Credential prints as a placeholder in every fmt verb, in slog and in JSON,
// and is never stored. Reveal gives the token back; a test pins that only the
// Matrix client calls it.
package actorcred

import (
	"fmt"
	"log/slog"
)

const placeholder = "[credential]"

// Credential is a token that must not leak. The zero value holds nothing.
type Credential struct{ token string }

// New wraps a token; an empty token gives the zero Credential.
func New(token string) Credential { return Credential{token: token} }

// IsZero reports whether there is no token.
func (c Credential) IsZero() bool { return c.token == "" }

// Reveal returns the token. Only the Matrix client may call it.
func (c Credential) Reveal() string { return c.token }

// String implements fmt.Stringer.
func (Credential) String() string { return placeholder }

// GoString implements fmt.GoStringer.
func (Credential) GoString() string { return placeholder }

// Format implements fmt.Formatter, so no verb prints the token.
func (Credential) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(placeholder)) }

// LogValue implements slog.LogValuer.
func (Credential) LogValue() slog.Value { return slog.StringValue(placeholder) }

// MarshalJSON implements json.Marshaler.
func (Credential) MarshalJSON() ([]byte, error) { return []byte(`"` + placeholder + `"`), nil }

// MarshalText implements encoding.TextMarshaler.
func (Credential) MarshalText() ([]byte, error) { return []byte(placeholder), nil }
