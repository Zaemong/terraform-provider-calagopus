// Command totpcode prints the current TOTP code for a base32 secret. testenv/up.sh
// uses it to turn on two-factor authentication for the test user.
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/Zaemong/terraform-provider-calagopus/internal/client"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: totpcode <base32 secret>")
		os.Exit(2)
	}
	code, err := client.TOTPCode(os.Args[1], time.Now())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(code)
}
