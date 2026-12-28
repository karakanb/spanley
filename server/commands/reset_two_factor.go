package commands

import (
	"context"
	"fmt"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
)

// ResetTwoFactor lets a server operator help someone who lost both their authenticator and recovery codes.
type ResetTwoFactor struct{}

func (*ResetTwoFactor) Name() string { return "user:reset-two-factor" }
func (*ResetTwoFactor) Description() string {
	return "Turn off two-factor login for someone who lost their authenticator and recovery codes"
}

func (*ResetTwoFactor) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "email", Description: "Email address of the account", Required: true}}
}

func (*ResetTwoFactor) Run(ctx context.Context, c *console.Console) error {
	email := strings.ToLower(strings.TrimSpace(c.Args[0]))
	n, err := db.Table("users").WhereEq("email", email).WhereNotNull("two_factor").Update(ctx, db.Values{"two_factor": nil, "remember_token": nil})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no account with two-factor login uses %s", email)
	}
	c.Successf("Two-factor login is off for %s. They can sign in with their password and set it up again.", email)
	return nil
}
