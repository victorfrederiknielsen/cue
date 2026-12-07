package store

// RunCost is one run of an item and its cost. Cost is nil when cue does not know it.
type RunCost struct {
	ID      string
	Status  string
	Cost    *float64
	Outcome string // runs.summary: the text of the run's outcome, "" when it gave none
}

// ItemRuns returns the runs that took an item in one generation, oldest first. The cost
// of a run is runs.cost when it is greater than 0, as the daily budget counts it. Else it
// is the cost in the run's usage record, which can be a real 0. A run with no usage
// record, or with usage source "none", has no known cost.
func (s *Store) ItemRuns(id string, gen int) ([]RunCost, error) {
	rows, err := s.DB.Query(`SELECT r.id, r.status, r.cost, u.cost, u.source, r.summary FROM item_runs ir
		JOIN runs r ON r.id = ir.run LEFT JOIN run_usage u ON u.run = r.id
		WHERE ir.item = ? AND ir.gen = ? ORDER BY r.started, ir.rowid`, id, gen)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RunCost{}
	for rows.Next() {
		var rc RunCost
		var runCost float64
		var usageCost *float64
		var source *string
		if err := rows.Scan(&rc.ID, &rc.Status, &runCost, &usageCost, &source, &rc.Outcome); err != nil {
			return nil, err
		}
		switch {
		case runCost > 0:
			c := runCost
			rc.Cost = &c
		case source != nil && *source != "none" && usageCost != nil:
			c := *usageCost
			rc.Cost = &c
		}
		out = append(out, rc)
	}
	return out, rows.Err()
}
