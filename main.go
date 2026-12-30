package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/vps-gb/terraform-provider-vpsgb/internal/provider"
)

// version is set by goreleaser at build time; "dev" for local builds.
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run with debug support for delve/IDE attachment")
	flag.Parse()

	// The registry namespace is the GitHub owner in lower case. There is no
	// registry release yet: configurations use dev_overrides until then.
	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/vps-gb/vpsgb",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err)
	}
}
