// Command hashpass lee una clave por stdin e imprime su hash bcrypt (costo 12) para ADMIN_PASSWORD_HASH.
//
//	cd backend && printf '%s' 'mi-clave' | go run ./cmd/hashpass
package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

func main() {
	clave, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && clave == "" {
		log.Fatalf("leer clave de stdin: %v", err)
	}
	clave = strings.TrimRight(clave, "\r\n")
	if clave == "" {
		log.Fatal("clave vacía")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(clave), 12)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(h))
}
