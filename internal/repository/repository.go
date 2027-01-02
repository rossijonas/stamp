// Package repository defines repository metadata shared across package
// managers and persisted snapshots.
package repository

// Info holds the name and URL of a third-party repository.
type Info struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}
