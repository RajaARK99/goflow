// Command devtoken prints a token for local tests. In production, tokens come
// from your login service.
package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"example.com/todo-api/internal/config"
)

const lifetime = time.Hour

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: devtoken <user-id>")
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": cfg.JWTIssuer,
		"aud": cfg.JWTAudience,
		"sub": os.Args[1],
		"exp": time.Now().Add(lifetime).Unix(),
	}).SignedString(cfg.JWTSecret)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(token)
}
