//go:build !unix

package update

import "errors"

func Restart(string) error { return errors.New("self-update is not supported on this platform") }

func ownedByMe(string) error { return nil }
