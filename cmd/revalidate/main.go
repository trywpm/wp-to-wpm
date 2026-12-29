package main

import (
	"flag"
	"log"
	"os"
	"slices"
	"strings"

	"wpm-migration/pkg/store"
)

// recheck-closures prunes non-permanent entries from state/closed-themes.json
// and state/closed-plugins.json. The next `update` run will re-fetch every removed
// slug from wp.org and re-add it only if the closure is still in effect.
// Entries that wp.org has since reversed drop out of the list and become
// eligible for migration again.
//
// ClosurePermanent entries stay unless -permanent is set. wp.org reopens some
// plugins that it reported as closed permanently.
func main() {
	permanent := flag.Bool("permanent", false, "Also prune permanent closures")
	flag.Parse()

	closedThemes, err := store.GetClosedThemes()
	if err != nil {
		log.Printf("warning: failed to read closed themes json: %v", err)
	}
	closedPlugins, err := store.GetClosedPlugins()
	if err != nil {
		log.Printf("warning: failed to read closed plugins json: %v", err)
	}

	themesBefore := len(closedThemes)
	var prunedThemes []string
	for slug, c := range closedThemes {
		if *permanent || c != store.ClosurePermanent {
			delete(closedThemes, slug)
			prunedThemes = append(prunedThemes, slug)
		}
	}

	pluginsBefore := len(closedPlugins)
	var prunedPlugins []string
	for slug, c := range closedPlugins {
		if *permanent || c != store.ClosurePermanent {
			delete(closedPlugins, slug)
			prunedPlugins = append(prunedPlugins, slug)
		}
	}

	if err := writeRevalidated("revalidated-themes.txt", prunedThemes); err != nil {
		log.Fatalf("failed to write revalidated-themes.txt: %v", err)
	}
	if err := writeRevalidated("revalidated-plugins.txt", prunedPlugins); err != nil {
		log.Fatalf("failed to write revalidated-plugins.txt: %v", err)
	}

	if err := store.SetClosedThemes(closedThemes); err != nil {
		log.Fatalf("failed to write closed themes: %v", err)
	}
	if err := store.SetClosedPlugins(closedPlugins); err != nil {
		log.Fatalf("failed to write closed plugins: %v", err)
	}

	log.Printf("themes: kept %d (removed %d of %d total)",
		len(closedThemes), themesBefore-len(closedThemes), themesBefore)
	log.Printf("plugins: kept %d (removed %d of %d total)",
		len(closedPlugins), pluginsBefore-len(closedPlugins), pluginsBefore)
}

// writeRevalidated writes a newline-delimited list of the pruned slugs to path.
// The update run that follows reads it.
func writeRevalidated(path string, slugs []string) error {
	slices.Sort(slugs)
	var data []byte
	if len(slugs) > 0 {
		data = []byte(strings.Join(slugs, "\n") + "\n")
	}
	return os.WriteFile(path, data, 0644)
}
