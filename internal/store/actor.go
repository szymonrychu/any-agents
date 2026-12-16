package store

// Actor is who did something, as stored in events and audit rows.
type Actor struct {
	Subject string `json:"subject"`
	Name    string `json:"name,omitempty"`
	Kind    string `json:"kind"` // person, helper, agent, system
	Via     string `json:"via,omitempty"`
	Client  string `json:"client,omitempty"`
}

// System is the actor of work the console does on its own.
var System = Actor{Subject: "system", Name: "console", Kind: "system"}
