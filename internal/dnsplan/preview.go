package dnsplan

// ZoneFileTexts renders every primary zone file of p, by path, with serial 0
// and no validation: the zones and records as zone-file text, for comparing
// two plans (a mock restore). It is not what is deployed (Render is: it
// validates, dates the serials and keeps them stable); a plan that cannot be
// rendered yields what could be, never an error.
func ZoneFileTexts(p Plan) (out map[string]string) {
	out = map[string]string{}
	defer func() {
		if recover() != nil {
			// A plan this version cannot read (a newer schema): show what rendered.
			return
		}
	}()
	for _, z := range sortedZones(&p) {
		if z.hold == holdStandby || !hasSource(z) {
			continue
		}
		for _, inst := range zoneInstances(&p, z) {
			if !inst.define {
				continue
			}
			out[inst.path] = renderZoneFile(z, inst.view, viewSets(z, inst.view), 0)
		}
	}
	return out
}
