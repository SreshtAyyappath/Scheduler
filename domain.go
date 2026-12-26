package main

import "scheduler/internal/schedule"

// Wire and storage models share the calendar aggregate's vocabulary.
type (
	Calendar    = schedule.Calendar
	Data        = schedule.Data
	Item        = schedule.Item
	Preferences = schedule.Preferences
	Proposal    = schedule.Proposal
	Task        = schedule.Task
	Intent      = schedule.Intent
)

func initial(zone string) Calendar { return schedule.Initial(zone, defaultModel()) }
