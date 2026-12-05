// Command tern-multica is a Tern-native Multica companion: always-visible views of your workspace next to
// the agent in the same Tern window. It talks to the Multica HTTP API only; it never touches your agent.
package main

import (
	"github.com/theblazehen/tern-multica/internal/cli"

	_ "github.com/theblazehen/tern-multica/internal/all" // registers every view and shell
)

func main() { cli.Main() }
