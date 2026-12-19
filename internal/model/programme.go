// Package model holds the schedule shared by collectors, storage and exports.
package model

import "time"

// Programme occupies the half-open interval [Start, Stop).
type Programme struct {
	Start, Stop        time.Time
	Title, Description string
}
