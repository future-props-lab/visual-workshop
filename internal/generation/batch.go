package generation

// Batch is frozen alongside the plan before preparing originals. Its output
// policy must not be supplied for the first time at final task admission.
type Batch struct {
	GridSize   int    `json:"grid_size"`
	GridOutput string `json:"grid_output"`
}

func (b *Batch) Validate(plan Plan) error {
	tasks, err := plan.Tasks()
	if err != nil {
		return err
	}
	if b == nil {
		if len(tasks) != 1 {
			return invalid()
		}
		return nil
	}
	if (b.GridSize != 4 && b.GridSize != 9) || b.GridSize != len(tasks) || (b.GridOutput != "nodes" && b.GridOutput != "composite") {
		return invalid()
	}
	for _, task := range tasks {
		args, err := object(task.Request.Arguments)
		if err != nil || text(args["kind"]) != "image" {
			return invalid()
		}
	}
	return nil
}
