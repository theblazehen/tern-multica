package mail

import (
	"slices"
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
)

// folder is one entry of the folder pane: a view, a saved view under Views, or the Pins tab of the views
// directory.
type folder struct {
	ID    string // stable key: the view id, "saved:<view id>", "pins"
	View  string // the registry view it shows
	Label string
	Icon  string
	Group string // "" for the ungrouped head entries (Home)
	Sub   bool   // a saved view, drawn indented under Views
	Ref   string // saved view ref (list.SavedRef) for Sub entries
}

// group is a labelled block of folders, as the Multica web sidebar groups its links.
type group struct {
	Name string
	IDs  []string
}

// folderGroups is the web sidebar's grouping. "pins" is the views directory's Pins tab unless a view of
// that id is registered. Registered ids not listed here land in a trailing "More" group, so a new view
// never goes missing; the window view is the ticket card above the groups, not a folder.
var folderGroups = []group{
	{"", []string{"home"}},
	{"Work", []string{"list", "mine", "board", "gantt", "frontier"}},
	{"Plan", []string{"projects", "views", "pins"}},
	{"Talk", []string{"inbox", "chat"}},
	{"Automate", []string{"autopilots", "agents"}},
}

// maxSaved caps the saved views listed under Views; the rest are one click away in the directory.
const maxSaved = 8

// labels are the folder names where the view's title is not what the web sidebar says.
var labels = map[string]string{"pins": "Pins"}

// buildFolders lays out the folder list for the registered views (id -> title) and the saved views.
// Groups lose ids that are not registered (pins stays as long as the views directory exists); empty
// groups are dropped.
func buildFolders(registered []string, titles map[string]string, saved []domain.IssueView, savedRef func(string) string) []folder {
	have := map[string]bool{}
	for _, id := range registered {
		have[id] = true
	}
	placed := map[string]bool{chrome.WindowID: true}
	var out []folder
	add := func(g, id string) {
		view := id
		if id == "pins" && !have["pins"] {
			if !have["views"] {
				return
			}
			view = "views"
		} else if !have[id] {
			return
		}
		placed[id] = true
		label := titles[id]
		if view != id || label == "" { // the Pins tab is not a view of its own
			label = labels[id]
		}
		if label == "" {
			label = id
		}
		out = append(out, folder{ID: id, View: view, Label: label, Icon: string(chrome.Icon(id)), Group: g})
		if id == "views" {
			out = append(out, savedFolders(saved, savedRef)...)
		}
	}
	for _, g := range folderGroups {
		for _, id := range g.IDs {
			add(g.Name, id)
		}
	}
	for _, id := range registered {
		if !placed[id] {
			add("More", id)
		}
	}
	return out
}

// savedFolders are the workspace's saved views as sub-folders of Views, by name, capped at maxSaved.
func savedFolders(saved []domain.IssueView, savedRef func(string) string) []folder {
	if savedRef == nil {
		return nil
	}
	vs := slices.Clone(saved)
	slices.SortStableFunc(vs, func(a, b domain.IssueView) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	var out []folder
	for i := range vs {
		if len(out) == maxSaved {
			break
		}
		v := vs[i]
		target := "list"
		if v.ScopeType == "my" {
			target = "mine"
		}
		out = append(out, folder{ID: "saved:" + v.ID, View: target, Label: v.Name, Icon: "funnel", Group: "Plan", Sub: true, Ref: savedRef(v.ID)})
	}
	return out
}

// topLevel are the folders that number keys reach (saved views have none).
func topLevel(fs []folder) []folder {
	out := make([]folder, 0, len(fs))
	for _, f := range fs {
		if !f.Sub {
			out = append(out, f)
		}
	}
	return out
}

// digitKeys are the jump keys in folder order: 1..9.
const digitKeys = "123456789"

func digitFor(i int) string {
	if i < 0 || i >= len(digitKeys) {
		return ""
	}
	return digitKeys[i : i+1]
}

func indexForDigit(key string) int {
	if len(key) != 1 {
		return -1
	}
	return strings.IndexByte(digitKeys, key[0])
}

// activeFolder is the folder that is showing: a saved view while its target view is up and no other
// folder was chosen since, the Pins tab while the views directory shows it, else the active view.
func activeFolder(fs []folder, active, saved string, pinsTab bool) string {
	if active == chrome.WindowID {
		return ""
	}
	if saved != "" {
		for _, f := range fs {
			if f.ID == saved && f.View == active {
				return saved
			}
		}
	}
	if pinsTab && active == "views" {
		for _, f := range fs {
			if f.ID == "pins" {
				return "pins"
			}
		}
	}
	for _, f := range fs {
		if f.ID == active {
			return active
		}
	}
	return ""
}

// stepFolder moves delta places from cur through fs, clamped (a folder list does not wrap); an unknown
// cur starts at the first folder. It returns the index.
func stepFolder(fs []folder, cur string, delta int) int {
	if len(fs) == 0 {
		return -1
	}
	i := slices.IndexFunc(fs, func(f folder) bool { return f.ID == cur })
	if i < 0 {
		return 0
	}
	return min(max(i+delta, 0), len(fs)-1)
}

// railDensity is how far the folder pane compresses so that every folder stays on screen in a short pane
// (a 800 px laptop screen): the web's spacing when it fits, else tighter rows and section gaps with a one-line
// ticket card, else also the saved views folded under one "Saved views ›" row (the active one stays).
type railDensity int

const (
	railRoomy railDensity = iota
	railTight
	railFolded
)

// Heights in css px, measured on rendered scenes. railChromePx is what the rail's
// scroller does not get of the pane: the frame's padding, the legend bar, the workspace head, Search /
// New issue and the data-source foot.
const (
	railChromePx   = 150
	sectionPx      = 35 // a section label with its gap (12 px above, 3 below)
	sectionTightPx = 25
	rowPx          = 30
	rowTightPx     = 26
	cardPx         = 92 // "This window" card: two title lines and the meta line, the gap to Home
	cardTightPx    = 70
)

// railFit is the roomiest density at which a rail of `sections` labels (This window included), `rows`
// top-level folders and `saved` saved views fits in a pane pxh px tall. When even the folded rail does
// not fit, the scroller takes the rest.
func railFit(pxh float64, sections, rows, saved int) railDensity {
	avail := pxh - railChromePx
	roomy := cardPx + float64(sections*sectionPx+(rows+saved)*rowPx)
	tight := cardTightPx + float64(sections*sectionTightPx+(rows+saved)*rowTightPx)
	switch {
	case roomy <= avail:
		return railRoomy
	case tight <= avail || saved == 0:
		return railTight
	default:
		return railFolded
	}
}

// railCounts are the inputs of railFit for a folder list: section labels (This window plus each named
// group), top-level folders and saved views.
func railCounts(fs []folder) (sections, rows, saved int) {
	sections = 1
	seen := map[string]bool{}
	for _, f := range fs {
		if f.Group != "" && !seen[f.Group] {
			seen[f.Group] = true
			sections++
		}
		if f.Sub {
			saved++
		} else {
			rows++
		}
	}
	return sections, rows, saved
}

// foldSaved hides the saved views of fs except the active one; n is how many there are (the fold row's
// count).
func foldSaved(fs []folder, active string) (vis []folder, n int) {
	vis = make([]folder, 0, len(fs))
	for _, f := range fs {
		if f.Sub {
			n++
			if f.ID != active {
				continue
			}
		}
		vis = append(vis, f)
	}
	return vis, n
}
