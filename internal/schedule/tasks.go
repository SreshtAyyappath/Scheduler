package schedule

// A pending external task contributes only its as-yet unallocated minutes.
// A completed calendar block counts toward the estimate, never remote completion.
func taskJobs(data Data, tasks []Task, now int64, days int, nextID func() string) []job {
	if len(tasks) == 0 {
		return nil
	}
	meta := map[string]*Item{}
	allocated := map[string]int{}
	for i := range data.Items {
		x := &data.Items[i]
		if x.Task == "" {
			continue
		}
		if x.Kind == "task" {
			meta[x.Task] = x
		}
		if x.Kind == "event" && x.Status != "skipped" && (x.Status == "done" || x.End > now) {
			allocated[x.Task] += int((x.End - x.Start) / minute)
		}
	}
	var jobs []job
	for _, task := range tasks {
		if task.Completed != "" {
			continue
		}
		x := NewItem(nextID(), task.Title, data.Prefs, data.Prefs.Session)
		if estimate := meta[task.ID]; estimate != nil {
			v := *estimate
			v.ID = x.ID
			v.Title = task.Title
			x = v
		}
		x.Task = task.ID
		x.Minutes -= allocated[task.ID]
		if x.Minutes > 0 {
			jobs = append(jobs, job{x, 0, days - 1})
		}
	}
	return jobs
}
