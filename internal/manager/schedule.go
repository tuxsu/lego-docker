package manager

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/tuxsu/lego-docker/internal/config"
)

type Schedule struct {
	Name      string    `json:"name"`
	Cron      string    `json:"cron"`
	Timezone  string    `json:"timezone"`
	NextCheck time.Time `json:"next_check"`
}

func (manager *Manager) Plan(name string, after time.Time) ([]Schedule, error) {
	plans := make([]Schedule, 0)
	for _, policy := range manager.configuration.Certificates {
		if name != "" && policy.Name != name {
			continue
		}
		schedule, expression, err := manager.schedule(policy)
		if err != nil {
			return nil, err
		}
		next := schedule.Next(after.In(schedule.(*cron.SpecSchedule).Location))
		if next.IsZero() {
			return nil, fmt.Errorf("certificate schedule has no next occurrence")
		}
		plans = append(plans, Schedule{
			Name: policy.Name, Cron: expression, Timezone: manager.configuration.Timezone, NextCheck: next,
		})
	}
	if name != "" && len(plans) == 0 {
		return nil, fmt.Errorf("unknown managed certificate name")
	}
	return plans, nil
}

func (manager *Manager) schedule(policy config.Certificate) (cron.Schedule, string, error) {
	expression := policy.Cron
	if expression == "" {
		expression = manager.configuration.Scheduler.Cron
	}
	if len(strings.Fields(expression)) != 5 {
		return nil, "", fmt.Errorf("certificate schedule requires five fields")
	}
	location, err := time.LoadLocation(manager.configuration.Timezone)
	if err != nil {
		return nil, "", fmt.Errorf("invalid schedule timezone")
	}
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	schedule, err := parser.Parse(expression)
	if err != nil {
		return nil, "", fmt.Errorf("invalid certificate schedule")
	}
	schedule.(*cron.SpecSchedule).Location = location
	return schedule, expression, nil
}
