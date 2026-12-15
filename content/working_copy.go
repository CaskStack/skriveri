package content

import "time"

// WorkingCopy is a private proposal for an existing entry. Base identifies
// the live snapshot and Version changes with each edit. A zero PublishAt
// leaves the proposal unscheduled. The actor is the user who last saved it.
type WorkingCopy struct {
	Entry                          *Entry
	Base, Version                  string
	PublishAt                      time.Time
	ActorID, ActorName, ActorEmail string
}
