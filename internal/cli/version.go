package cli

import (
	"fmt"
	"strings"

	"github.com/asimmons91/zilant/internal/buildinfo"
	"github.com/asimmons91/zilant/internal/metadata"
)

func versionText(reg *metadata.Registry) string {
	info := buildinfo.Current()
	var sb strings.Builder
	fmt.Fprintf(&sb, "zilant %s\n", info.Version)
	fmt.Fprintf(&sb, "commit: %s\n", info.Commit)
	fmt.Fprintf(&sb, "build date: %s\n", info.BuildDate)
	fmt.Fprintf(&sb, "go: %s\n", info.GoVersion)
	if reg == nil {
		sb.WriteString("metadata pack: none\n")
		sb.WriteString("dragonruby profiles: none\n")
		return sb.String()
	}
	packs := reg.Profiles()
	if len(packs) == 0 {
		sb.WriteString("metadata pack: none\n")
	} else {
		parts := make([]string, 0, len(packs))
		for _, p := range packs {
			parts = append(parts, fmt.Sprintf("schema %d; profile %s (release %s)", p.MetadataSchemaVersion, p.ProfileID, p.ReleaseVersion))
		}
		sb.WriteString("metadata pack: " + strings.Join(parts, ", ") + "\n")
	}
	profiles := reg.SupportedVersions()
	if len(profiles) == 0 {
		sb.WriteString("dragonruby profiles: none\n")
	} else {
		ids := make([]string, 0, len(profiles))
		for _, v := range profiles {
			ids = append(ids, "dragonruby-"+v)
		}
		sb.WriteString("dragonruby profiles: " + strings.Join(ids, ", ") + "\n")
	}
	return sb.String()
}

func runVersion(opts *RunOptions, cli *CLI, p *printer) int {
	reg := opts.Metadata
	if reg == nil {
		var err error
		reg, err = metadata.Default()
		if err != nil {
			fatalLine(p, *opts, cli, "internal error: embedded metadata unavailable: "+err.Error())
			return 2
		}
	}
	p.out(versionText(reg))
	return 0
}
