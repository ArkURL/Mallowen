package domain

// Conflict records a field where two devices had different values and the
// field-level last-writer-wins rule kept one of them. Values are stored in the
// same JSON encoding as operation values.
type Conflict struct {
	ID          string
	Entity      string
	EntityID    string
	Field       string
	KeptValue   string
	OtherValue  string
	KeptHLC     string
	OtherHLC    string
	CreatedAt   int64
	DismissedAt int64
}
