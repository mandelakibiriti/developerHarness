package main

import (
	"bufio"
	"fmt"
	"os"

	"github.com/devex/harness/internal/harness"
	"github.com/devex/harness/internal/localdb"
)

// cmdSecret is `harness secret new|import|show|status`: the one string that signs this install in
// to the store and encrypts its backups. It never leaves this machine; see localdb/secret.go.
func cmdSecret(args []string) {
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	switch args[0] {
	case "new":
		s, err := localdb.NewSecret()
		fatal(err)
		fmt.Println(s)
		fmt.Fprintln(os.Stderr, "Saved to", localdb.SecretPath()+". Keep a copy somewhere safe (a password manager):")
		fmt.Fprintln(os.Stderr, "without it, backups made with it cannot be opened. Next, on the store, set")
		fmt.Fprintln(os.Stderr, "HARNESS_STORE_TOKEN_SHA256 to the output of `harness secret show store-hash`.")
	case "import":
		replace := len(args) > 1 && args[1] == "--replace"
		s, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fatal(localdb.ImportSecret(s, replace))
		fmt.Println("saved to", localdb.SecretPath())
	case "show":
		what := "secret"
		if len(args) > 1 {
			what = args[1]
		}
		v, err := harness.SecretValue(what)
		fatal(err)
		fmt.Println(v)
		// on stderr, so a pipe gets only the value: which secret it came from, as a running
		// harness started from another terminal may use another one
		from := "from " + localdb.SecretPath()
		if os.Getenv("HARNESS_SECRET_FILE") != "" {
			from += " (HARNESS_SECRET_FILE in this terminal)"
		}
		fmt.Fprintln(os.Stderr, from+"; the harness's Settings › Secret shows the one it uses")
	case "status":
		s, err := localdb.ReadSecret()
		fatal(err)
		if s == nil {
			fmt.Println("no secret: `harness secret new`, or `harness secret import` with the one from your other machine")
			return
		}
		fmt.Println("secret at", localdb.SecretPath())
		if _, err := os.Stat(localdb.KeyPath()); err == nil {
			fmt.Println("older backups still open with", localdb.KeyPath())
		}
	default:
		usage()
		os.Exit(2)
	}
}
