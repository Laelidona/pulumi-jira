// Command pulumi-resource-jira is the Pulumi resource plugin for Jira Cloud configuration.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/Laelidona/pulumi-jira/provider"
)

func main() {
	prov, err := provider.New()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := prov.Run(context.Background(), provider.Name, provider.Version); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
