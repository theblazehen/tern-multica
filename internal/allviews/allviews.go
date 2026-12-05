// Package allviews blank-imports every view so their init functions register them (no shells).
package allviews

import (
	_ "github.com/theblazehen/tern-multica/internal/view/agents"
	_ "github.com/theblazehen/tern-multica/internal/view/autopilots"
	_ "github.com/theblazehen/tern-multica/internal/view/board"
	_ "github.com/theblazehen/tern-multica/internal/view/chat"
	_ "github.com/theblazehen/tern-multica/internal/view/detail"
	_ "github.com/theblazehen/tern-multica/internal/view/frontier"
	_ "github.com/theblazehen/tern-multica/internal/view/gantt"
	_ "github.com/theblazehen/tern-multica/internal/view/home"
	_ "github.com/theblazehen/tern-multica/internal/view/inbox"
	_ "github.com/theblazehen/tern-multica/internal/view/list"
	_ "github.com/theblazehen/tern-multica/internal/view/projects"
	_ "github.com/theblazehen/tern-multica/internal/view/views"
	_ "github.com/theblazehen/tern-multica/internal/view/window"
)
