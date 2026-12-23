package domain

// Project groups todos.
type Project struct {
	ID         string
	Name       string
	Color      string
	Rank       string
	ArchivedAt int64
	CreatedAt  int64
	UpdatedAt  int64
	DeletedAt  int64
}

// Todo is a node in a project's tree. ParentID is empty for a root todo.
type Todo struct {
	ID          string
	ProjectID   string
	ParentID    string
	Rank        string
	Title       string
	NoteMD      string
	Tags        string
	Status      int // 0 open, 1 done, 2 canceled
	Priority    int
	DueAt       int64
	StartAt     int64
	CompletedAt int64
	ArchivedAt  int64
	CreatedAt   int64
	UpdatedAt   int64
	DeletedAt   int64
}

// Done reports whether the todo is completed.
func (t Todo) Done() bool { return t.Status == 1 }

// Comment is a rich-text comment on a todo, stored as Markdown.
type Comment struct {
	ID        string
	TodoID    string
	BodyMD    string
	PinnedAt  int64
	CreatedAt int64
	UpdatedAt int64
	DeletedAt int64
}
