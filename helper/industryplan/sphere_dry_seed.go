package industryplan

func sphereDryEnabled(req Request, r Result) bool {
	return req.Dyson.Mode == "sphere" &&
		(req.Preference == "energy" || req.Preference == "logistics") && len(r.Planets) >= 3 && r.Plan.MachineCount >= 2048
}
