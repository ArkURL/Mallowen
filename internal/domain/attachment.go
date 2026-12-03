package domain

// Attachment is an image or file stored in the content-addressed blob store.
// Comments reference it as mallowen://attachment/<ID>.
type Attachment struct {
	ID        string
	Sha256    string
	Mime      string
	Bytes     int64
	Width     int
	Height    int
	Filename  string
	CreatedAt int64
}
