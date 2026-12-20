package sessions

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/lineage"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	maxQuery   = 200
	maxSnippet = 300
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

type hitRow struct {
	ID        int64     `db:"id"`
	SessionID string    `db:"session_id"`
	Agent     string    `db:"agent"`
	Name      string    `db:"name"`
	ItemID    string    `db:"item_id"`
	Seq       int64     `db:"seq"`
	At        time.Time `db:"at"`
	Role      string    `db:"role"`
	Kind      string    `db:"kind"`
	Text      string    `db:"text"`
}

// SessionSearch implements contract.Sessions: items whose text contains the query, newest first.
func (s *Service) SessionSearch(ctx context.Context, in contract.SessionSearchIn) (ops.List[contract.SessionHit], error) {
	if strings.TrimSpace(in.Query) == "" || utf8.RuneCountInString(in.Query) > maxQuery {
		return ops.List[contract.SessionHit]{}, ops.Invalid("query must be 1 to %d characters and not blank", maxQuery)
	}
	var afterAt *time.Time
	var afterID int64
	if in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(in.Cursor)
		ts, id, ok := strings.Cut(string(raw), "|")
		at, perr := time.Parse(time.RFC3339Nano, ts)
		n, ierr := strconv.ParseInt(id, 10, 64)
		if err != nil || !ok || perr != nil || ierr != nil {
			return ops.List[contract.SessionHit]{}, ops.Invalid("cursor is not one this service gave out")
		}
		afterAt, afterID = &at, n
	}
	var since *time.Time
	if !in.Since.IsZero() {
		since = &in.Since
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	scope, err := lineage.Of(ctx, s.o.Pool, s.o.Reads, s.o.ProjectOf)
	if err != nil {
		return ops.List[contract.SessionHit]{}, err
	}
	pin, err := lineage.Project(ctx, s.o.Pool, s.o.ProjectOf, in.ProjectID)
	if err != nil {
		return ops.List[contract.SessionHit]{}, err
	}
	rows, err := store.Many[hitRow](ctx, s.o.Pool, `SELECT i.id, i.session_id, s.agent, s.name, i.item_id, i.seq, i.at, i.role, i.kind, i.text
		FROM session_items i JOIN sessions s ON s.id = i.session_id
		WHERE ($1 OR s.id = ANY($2)) AND s.state <> 'deleted' AND ($3 = '' OR s.agent = $3) AND ($4::timestamptz IS NULL OR i.at >= $4)
		AND i.text IS NOT NULL AND i.text ILIKE $5 ESCAPE '\'
		AND ($6::timestamptz IS NULL OR (i.at, i.id) < ($6, $7)) AND ($9 = '' OR s.project_id = $9)
		ORDER BY i.at DESC, i.id DESC LIMIT $8`,
		scope.All, scope.IDs, in.Agent, since, "%"+likeEscaper.Replace(in.Query)+"%", afterAt, afterID, limit+1, pin)
	if err != nil {
		return ops.List[contract.SessionHit]{}, err
	}
	out := ops.List[contract.SessionHit]{}
	for i, r := range rows {
		if i == limit {
			last := rows[limit-1]
			out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(last.At.Format(time.RFC3339Nano) + "|" + strconv.FormatInt(last.ID, 10)))
			break
		}
		out.Items = append(out.Items, contract.SessionHit{
			SessionID: r.SessionID, Agent: agentRef(r.Agent), SessionName: s.o.Mask(r.Name), ItemID: r.ItemID, Seq: r.Seq, At: r.At,
			Role: contract.ItemRole(r.Role), Kind: contract.ItemKind(r.Kind), Snippet: snippet(s.o.Mask(r.Text), in.Query),
		})
	}
	return out, nil
}

// snippet is at most maxSnippet runes of text around the first match of query, or its start when
// masking hid the match.
func snippet(text, query string) string {
	runes := []rune(text)
	if len(runes) <= maxSnippet {
		return text
	}
	at := runeIndexFold(runes, []rune(query))
	start := max(0, at-(maxSnippet-utf8.RuneCountInString(query))/2)
	start = min(start, len(runes)-maxSnippet)
	return string(runes[start : start+maxSnippet])
}

func runeIndexFold(text, query []rune) int {
	q := string(query)
	for i := 0; i+len(query) <= len(text); i++ {
		if strings.EqualFold(string(text[i:i+len(query)]), q) {
			return i
		}
	}
	return 0
}
