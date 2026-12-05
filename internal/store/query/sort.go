package query

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Sort orders issues in place with the server's rules (issue_table_rows.go): position is always
// ascending; priority urgent→none; status by catalog board order; start/due/last_activity and
// property values put empty values last in both directions; ties break on created_at DESC, id
// DESC (last_activity: id DESC only).
func Sort(issues []*domain.Issue, s domain.TableSort, c *Context) {
	field := s.Field
	if field == "" {
		field = "position"
	}
	desc := s.Direction == "desc"
	if field == "position" {
		desc = false
	}
	// The id tie-break makes the order total (ids are unique), so an unstable sort gives the same
	// result as a stable one at a fraction of the comparisons (n·log n instead of n·log² n).
	slices.SortFunc(issues, func(a, b *domain.Issue) int {
		if r := compareField(a, b, field, desc, c); r != 0 {
			return r
		}
		if field != "last_activity" {
			if r := b.CreatedAt.Compare(a.CreatedAt.Time); r != 0 {
				return r
			}
		}
		return cmp.Compare(b.ID, a.ID)
	})
}

func dirCmp(r int, desc bool) int {
	if desc {
		return -r
	}
	return r
}

// nullsLast compares optional values: empty values sort after present ones regardless of desc.
func nullsLast(aEmpty, bEmpty bool, cmpPresent func() int, desc bool) int {
	switch {
	case aEmpty && bEmpty:
		return 0
	case aEmpty:
		return 1
	case bEmpty:
		return -1
	}
	return dirCmp(cmpPresent(), desc)
}

func compareField(a, b *domain.Issue, field string, desc bool, c *Context) int {
	switch field {
	case "position":
		return cmp.Compare(a.Position, b.Position)
	case "priority":
		return dirCmp(cmp.Compare(a.Priority.Rank(), b.Priority.Rank()), desc)
	case "status":
		return dirCmp(cmp.Compare(c.StatusRank(a.Status), c.StatusRank(b.Status)), desc)
	case "title":
		return dirCmp(cmp.Compare(lower(a.Title), lower(b.Title)), desc)
	case "created_at":
		return dirCmp(a.CreatedAt.Compare(b.CreatedAt.Time), desc)
	case "updated_at":
		return dirCmp(a.UpdatedAt.Compare(b.UpdatedAt.Time), desc)
	case "last_activity":
		return nullsLast(a.LastActivityAt.IsZero(), b.LastActivityAt.IsZero(), func() int { return a.LastActivityAt.Compare(b.LastActivityAt.Time) }, desc)
	case "start_date":
		return nullsLast(a.StartDate.IsZero(), b.StartDate.IsZero(), func() int { return a.StartDate.Compare(b.StartDate.Time) }, desc)
	case "due_date":
		return nullsLast(a.DueDate.IsZero(), b.DueDate.IsZero(), func() int { return a.DueDate.Compare(b.DueDate.Time) }, desc)
	}
	if defID, ok := strings.CutPrefix(field, "property:"); ok {
		av, aok := sortableProperty(a, defID, c)
		bv, bok := sortableProperty(b, defID, c)
		return nullsLast(!aok, !bok, func() int { return compareAny(av, bv) }, desc)
	}
	return 0
}

// sortableProperty returns a comparable scalar: numbers numeric, select by option order, other
// strings lexicographic; arrays and missing values are "empty".
func sortableProperty(is *domain.Issue, defID string, c *Context) (any, bool) {
	v, ok := propertyValue(is, defID)
	if !ok {
		return nil, false
	}
	switch x := v.(type) {
	case float64:
		return x, true
	case bool:
		if x {
			return 1.0, true
		}
		return 0.0, true
	case string:
		if def := c.Properties[defID]; def != nil && def.Type == domain.PropSelect {
			for i, o := range def.Config.Options {
				if o.ID == x {
					return float64(i), true
				}
			}
		}
		return x, true
	}
	return nil, false
}

func compareAny(a, b any) int {
	af, aNum := a.(float64)
	bf, bNum := b.(float64)
	if aNum && bNum {
		return cmp.Compare(af, bf)
	}
	return cmp.Compare(toString(a), toString(b))
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}
