// Package ultra implements Ultra-Coding: a mode of the agent in which the model that the user
// chose (the Team Leader) works with a team of other models that the user picked.
//
// The user chooses the number of members (2 to 8, besides the leader) and every member with buttons in the
// interface; Relay does not rank or suggest models. The package has no network code of its own:
// models are called through a Caller that the server provides, so everything here can be tested
// without a running backend.
package ultra

import (
	"relay/internal/proto"
)

// ModeName is the name of the mode. It is switched on only with /mode (or the ULTRA-CODE button),
// and only with the agent.
const ModeName = "ultra"

// MinTeam and MaxTeam bound the number of team members: the models that help the leader. The
// leader is not counted: a team of 2 is the leader and 2 more models.
const (
	MinTeam = 2
	MaxTeam = 8
)

// Warning is shown (with buttons Agree / Cancel) before the mode is enabled.
const Warning = proto.UltraWarning

// Cost says what using a model costs, as far as that is known.
type Cost int

const (
	CostUnknown Cost = iota // no reliable price: never call such a model "free"
	CostFree                // runs on this computer
	CostPaid                // a price is known and it is not zero
)

func (c Cost) String() string {
	switch c {
	case CostFree:
		return "free"
	case CostPaid:
		return "paid"
	}
	return "price unknown"
}

// Candidate is a model that can join the team.
type Candidate struct {
	ID       string // "provider/name", or the id from config.toml
	Provider string
	Name     string
	Local    bool    // runs on this computer (no API fee)
	PriceIn  float64 // USD per 1M input tokens; 0 means "not known" for a model that is not local
	PriceOut float64
	// Available: the provider can be used now (it has a key, it is not resting after a limit).
	Available bool
	Why       string // why it is not available
}

// CostClass is the only place that decides what is free and what is paid.
func (c Candidate) CostClass() Cost {
	switch {
	case c.Local:
		return CostFree
	case c.PriceIn > 0 || c.PriceOut > 0:
		return CostPaid
	}
	return CostUnknown
}

// Member is a model of the team, chosen by the user.
type Member struct {
	Candidate
}
