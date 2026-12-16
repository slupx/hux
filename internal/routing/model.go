package routing

import (
	"time"

	"github.com/google/uuid"
)

type Target struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Secret    string    `json:"secret,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Pipe struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Connection struct {
	ID       uuid.UUID `json:"id"`
	PipeID   uuid.UUID `json:"pipe_id"`
	TargetID uuid.UUID `json:"target_id"`
}

type Event struct {
	ID        uuid.UUID `json:"id"`
	PipeID    uuid.UUID `json:"pipe_id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
