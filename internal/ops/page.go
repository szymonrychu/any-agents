package ops

// Limit is the page size of a list: 1 to 200, default 50 (the schema says so;
// a handler calls Or to read it).
type Limit int

// The page size bounds.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Or returns the limit, or def when the caller sent none.
func (l Limit) Or(def int) int {
	if l == 0 {
		return def
	}
	return int(l)
}

// Page is embedded in the input of every list operation.
type Page struct {
	Limit  Limit  `json:"limit,omitempty" jsonschema:"page size, 1 to 200 (default 50)"`
	Cursor string `json:"cursor,omitempty" jsonschema:"opaque cursor from next_cursor of the previous page"`
}

// List is the output of every list operation.
type List[T any] struct {
	Items      []T    `json:"items" jsonschema:"the page, in the order stated by the operation"`
	NextCursor string `json:"next_cursor" jsonschema:"cursor of the next page; empty on the last page"`
}
