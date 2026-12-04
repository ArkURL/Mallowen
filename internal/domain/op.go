package domain

// Op is one field-level operation in the local log. It is the unit the sync
// engine exchanges and the activity view reads.
type Op struct {
	ID        string
	DeviceID  string
	Entity    string
	EntityID  string
	Field     string
	Value     string
	HLC       string
	CreatedAt int64
}
