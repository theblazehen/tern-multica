package adaptive

import "github.com/theblazehen/tern-multica/internal/app"

// homeID is the start page view; it leads navigation in every mode when it is registered.
const homeID = "home"

// orderIDs is the navigation order: Home first, then the registry's order.
func orderIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == homeID {
			out = append(out, id)
		}
	}
	for _, id := range ids {
		if id != homeID {
			out = append(out, id)
		}
	}
	return out
}

// order is the registry's views in navigation order (Home first).
func order(r *app.Registry) []app.View {
	vs := r.Views()
	ids := make([]string, len(vs))
	for i, v := range vs {
		ids[i] = v.ID()
	}
	out := make([]app.View, 0, len(vs))
	for _, id := range orderIDs(ids) {
		v, _ := r.Get(id)
		out = append(out, v)
	}
	return out
}

// indexOf is the position of view id in vs (0 when absent).
func indexOf(vs []app.View, id string) int {
	for i, v := range vs {
		if v.ID() == id {
			return i
		}
	}
	return 0
}

// ring gives the wrapped previous and next index around cur in n views.
func ring(n, cur int) (prev, next int) {
	if n == 0 {
		return 0, 0
	}
	return (cur - 1 + n) % n, (cur + 1) % n
}

// step moves the active view by delta in navigation order, wrapping.
func step(r *app.Registry, delta int) {
	vs := order(r)
	if len(vs) == 0 {
		return
	}
	prev, next := ring(len(vs), indexOf(vs, r.Active))
	if delta < 0 {
		r.Go(vs[prev].ID())
	} else {
		r.Go(vs[next].ID())
	}
}

// digitIndex maps a number-row key onto a view index for n views: 1-9 are views 1-9, 0 is view 10.
func digitIndex(name string, n int) (int, bool) {
	if len(name) != 1 || name[0] < '0' || name[0] > '9' {
		return 0, false
	}
	i := int(name[0] - '1')
	if name == "0" {
		i = 9
	}
	return i, i < n
}

// digitLabel is the number-row key of view index i ("" past the tenth view).
func digitLabel(i int) string {
	switch {
	case i >= 0 && i < 9:
		return string(rune('1' + i))
	case i == 9:
		return "0"
	}
	return ""
}
