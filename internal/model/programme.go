// Package model holds the schedule shared by collectors, storage and exports.
package model

import "time"

// Programme occupies the half-open interval [Start, Stop).
type Programme struct {
	Start       time.Time `json:"start"`
	Stop        time.Time `json:"stop"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
}
