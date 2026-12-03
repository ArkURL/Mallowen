package domain

// Reminder is a scheduled notification for a todo.
type Reminder struct {
	ID        string
	TodoID    string
	FireAt    int64
	Timezone  string
	RRule     string
	Channels  string
	Enabled   bool
	CreatedAt int64
	UpdatedAt int64
	DeletedAt int64
}
