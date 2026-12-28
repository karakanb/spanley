package feature_test

import (
	"net/url"
	"testing"

	"go.laravel.com/factory"
	"go.laravel.com/hash"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestLoginAllowsTenAttemptsPerMinuteForEachAccount(t *testing.T) {
	client := tests.New(t)
	password, err := hash.Make(client.Context(), "correct-password")
	if err != nil {
		t.Fatal(err)
	}
	withPassword := func(_ *factory.Faker, user *models.User) { user.Password = &password }
	ada, grace := client.Create(factories.User.State(withPassword)), client.Create(factories.User.State(withPassword))
	attempt := func(user models.User, password string) url.Values {
		return url.Values{"email": {user.Email}, "password": {password}}
	}

	// A successful login clears the earlier failures.
	client.Post("/login", attempt(ada, "wrong")).AssertInvalid("email")
	client.Post("/login", attempt(ada, "correct-password")).AssertRedirect("/dashboard")
	client.Post("/logout", url.Values{})

	for range 10 {
		client.Post("/login", attempt(ada, "wrong")).AssertInvalidMessage("email", "credentials")
	}
	client.Post("/login", attempt(ada, "correct-password")).AssertInvalidMessage("email", "Too many login attempts").AssertGuest()
	client.Post("/login", attempt(grace, "correct-password")).AssertRedirect("/dashboard")
}
