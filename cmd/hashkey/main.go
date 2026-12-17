// Command hashkey prints the bcrypt hash of an admin key, for HASHED_KEY.
//
// In a terminal it prompts for the key twice without echoing it:
//
//	go run ./cmd/hashkey
//
// Otherwise it reads the key from stdin (one line):
//
//	printf %s "$KEY" | go run ./cmd/hashkey
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

const cost = 12

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	key, err := readKey()
	if err != nil {
		return err
	}
	if key == "" {
		return errors.New("key is empty")
	}
	if len(key) > 72 {
		return errors.New("key is longer than 72 bytes, bcrypt's limit")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(key), cost)
	if err != nil {
		return err
	}
	fmt.Println(string(hash))
	return nil
}

func readKey() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	first, err := prompt(fd, "Admin key: ")
	if err != nil {
		return "", err
	}
	second, err := prompt(fd, "Again: ")
	if err != nil {
		return "", err
	}
	if first != second {
		return "", errors.New("keys don't match")
	}
	return first, nil
}

func prompt(fd int, label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return string(b), err
}
