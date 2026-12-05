package list

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/store"
)

// bigCtx opens the large generated fixture (go run ./tools/genbig -out out/big; TM_BIG overrides)
// with the catalogs loaded.
func bigCtx(b *testing.B) *app.Ctx {
	b.Helper()
	dir := os.Getenv("TM_BIG")
	if dir == "" {
		dir = filepath.Join("..", "..", "..", "out", "big")
	}
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		b.Skipf("fixture %s missing (go run ./tools/genbig)", dir)
	}
	src, _ := api.ParseSource("fixture:" + dir)
	s, err := store.Open(context.Background(), store.Options{Source: src, StateDir: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(s.Close)
	deadline := time.Now().Add(60 * time.Second)
	for {
		_, a := s.Issues()
		_, st := s.Statuses()
		_, w := s.Workflows()
		_, t := s.TaskSnapshot()
		_, p := s.Projects()
		_, m := s.Me()
		_, ag := s.Agents()
		_, mb := s.Members()
		_, l := s.Labels()
		if a.Loaded && st.Loaded && w.Loaded && t.Loaded && p.Loaded && m.Loaded && ag.Loaded && mb.Loaded && l.Loaded {
			return &app.Ctx{Store: s}
		}
		if time.Now().After(deadline) {
			b.Fatal("timeout loading fixture")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// warm renders until the lazily loaded resources a render asks for have arrived.
func warm(render func()) {
	for range 4 {
		render()
		time.Sleep(300 * time.Millisecond)
	}
}

var benchSizes = []struct {
	name string
	sz   app.Size
}{
	{"Compact", app.Size{Cols: 56, Rows: 90, Density: app.Compact}},
	{"Normal", app.Size{Cols: 110, Rows: 90, Density: app.Normal}},
	{"Wide", app.Size{Cols: 200, Rows: 50, Density: app.Wide}},
}

// BenchmarkRender measures one list render (and a cursor key + render) over ~5k issues.
func BenchmarkRender(b *testing.B) {
	c := bigCtx(b)
	for _, s := range append(benchSizes, struct {
		name string
		sz   app.Size
	}{"Master", app.Size{Cols: 80, Rows: 50, Density: app.Normal, Master: true}}) {
		v := newView(kindList)
		warm(func() { v.Render(c, s.sz) })
		b.Run(s.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				tern.Nodes(v.Render(c, s.sz)).Node()
			}
		})
		b.Run(s.name+"/key-j", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				v.Key(c, tern.Key{Name: "j"})
				tern.Nodes(v.Render(c, s.sz)).Node()
			}
		})
	}
}
