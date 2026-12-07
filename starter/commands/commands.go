// Package commands holds the application's console commands. Skriveri adds
// its own skriveri:* commands; run `laravel list` to see them all.
package commands

import laravel "go.laravel.com"

// All is the application's commands, registered in bootstrap/app.go.
var All = []laravel.Command{
	&CreateUser{},
}
