package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/dector/kdly/pkg/parser"
)

var supportedManifestVersions = []string{"0.0.1"}

func main() {
	args := os.Args[1:]
	if len(args) != 2 || args[0] != "check" {
		fmt.Fprintln(os.Stderr, "usage: artil check <manifest.kdl>")
		os.Exit(2)
	}

	path := args[1]
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "artil:", err)
		os.Exit(1)
	}
	if err := checkManifest(string(data)); err != nil {
		fmt.Fprintf(os.Stderr, "artil: %s: %v\n", path, err)
		os.Exit(1)
	}
}

func checkManifest(input string) error {
	doc, err := parser.New().
		WithAllowDuplicateProperties(true).
		WithDisableTypeAnnotations(true).
		WithPreserveComments(false).
		Parse(input)
	if err != nil {
		return fmt.Errorf("invalid KDL: %w", err)
	}
	if len(doc.Nodes) != 1 || doc.Nodes[0].Name != "artil" {
		return errors.New("expected exactly one top-level artil node")
	}

	root := doc.Nodes[0]
	if len(root.Arguments) != 0 || len(root.Children) != 0 {
		return errors.New("artil does not accept arguments or child nodes")
	}
	if len(root.Properties) != 1 || root.Properties[0].Key != "v" || root.Properties[0].Value.Type != parser.ValueTypeString {
		return errors.New("artil requires exactly one property, v, with a string value")
	}
	version := root.Properties[0].Value.Value
	if !slices.Contains(supportedManifestVersions, version) {
		return fmt.Errorf("unsupported manifest version %q (supported versions: %s)", version, strings.Join(supportedManifestVersions, ", "))
	}
	return nil
}
