// Command vspx is vsp with the extensions of this repository built in. It
// takes every flag, command and setting vsp does.
package main

import (
	"fmt"
	"os"

	"github.com/gorynychzmey/vsp-extensions/ctsplus"
	"github.com/gorynychzmey/vsp-extensions/customizing"
	"github.com/gorynychzmey/vsp-extensions/forms"
	"github.com/gorynychzmey/vsp-extensions/idoc"
	"github.com/gorynychzmey/vsp-extensions/sxci"
	"github.com/gorynychzmey/vsp-extensions/trimport"
	"github.com/oisee/vibing-steampunk/pkg/vsp"
)

// Set at build time, as for vsp.
var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"

	// UpdatePublicKeys is the Ed25519 key (base64 of the raw 32 bytes, a
	// comma-separated list during a rotation) that signs checksums.txt of a
	// vspx release. Set at build time from the repository variable
	// VSPX_UPDATE_PUBLIC_KEYS; without it `vspx update` refuses to install.
	UpdatePublicKeys = ""
)

func main() {
	vsp.Version, vsp.Commit, vsp.BuildDate = Version, Commit, BuildDate
	// `vspx update` updates vspx from this repository's releases, never to a
	// plain vsp.
	vsp.ReleaseRepo, vsp.UpdateProgramName, vsp.UpdatePublicKeys = "gorynychzmey/vsp-extensions", "vspx", UpdatePublicKeys
	vsp.UpdateAssetName = assetName
	exitWithParent()
	if err := applyProfile(); err != nil {
		fmt.Fprintf(os.Stderr, "vspx: %v\n", err)
		os.Exit(2)
	}
	vsp.Run(forms.New(), sxci.New(), idoc.New(), trimport.New(), ctsplus.New(), customizing.New())
}

// assetName is the release workflow's name for the binary of a platform.
func assetName(tag, goos, goarch string) string {
	name := fmt.Sprintf("vspx-%s-%s-%s", tag, goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}
