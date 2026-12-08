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
	// ServerSeq is the server's sequence for this op, or 0 while it is
	// still waiting to be pushed.
	ServerSeq int64
	// Remote marks an op pulled from the server, so it is never pushed back.
	Remote bool
}
