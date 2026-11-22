package flavor

// Coverage returns the lines that a review copies into its Coverage section: the chain of flavors, one line
// for each override with the flavor that holds it and whether it is current, the version of the gadfly that
// resolved the flavor, and a warning when the plugin is at another version than that gadfly.
func Coverage(chain Chain, records []Record, gadflyVersion, pluginVersion string) []string {
	lines := []string{"flavor: " + chain.String()}
	// A flavor that an extension supplies is as old as that extension's last sync, so the review says when
	// that was, and says a later sync that failed.
	for _, layer := range chain {
		if layer.Extension == "" {
			continue
		}
		lines = append(lines, "extension: "+layer.Extension+", synced "+layer.Synced.SyncedAt)
		if layer.Synced.LastError != "" {
			lines = append(lines, "warning: the extension "+layer.Extension+" could not refresh its flavor at "+layer.Synced.TriedAt+": "+layer.Synced.LastError)
		}
	}
	for _, r := range records {
		state := "current"
		if r.Behind {
			state = "behind"
			if r.ReplacesVersion != "" {
				state += " since " + r.ReplacesVersion
			}
		}
		lines = append(lines, "override: "+r.Path+" by "+r.Flavor+" ("+state+")")
	}
	lines = append(lines, "gadfly: "+gadflyVersion)
	if pluginVersion != "" && pluginVersion != gadflyVersion {
		lines = append(lines, "warning: the plugin is at "+pluginVersion+" and gadfly is at "+gadflyVersion)
	}
	return lines
}
