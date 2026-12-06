//go:build cgo && opengl2

package main

import (
	"log"

	"project/backend/app"
	"project/internal/native"
)

func main() {
	backend := app.NewApp()
	if err := native.Run(backend, func() (string, string, error) {
		credentials, err := backend.GetCredentials()
		return credentials.ClientID, credentials.ClientSecret, err
	}); err != nil {
		log.Fatal(err)
	}
}
