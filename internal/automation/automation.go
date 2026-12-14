package automation

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

// Scheduler wraps robfig/cron/v3 for scheduled Omni automations (§4.18).
type Scheduler struct {
	mu      sync.Mutex
	cron    *cron.Cron
	entries map[string]cron.EntryID
}

func NewScheduler() *Scheduler {
	return &Scheduler{
		cron:    cron.New(),
		entries: make(map[string]cron.EntryID),
	}
}

func (s *Scheduler) Start() { s.cron.Start() }
func (s *Scheduler) Stop()  { s.cron.Stop() }

// Schedule registers or replaces a 5-field cron job.
func (s *Scheduler) Schedule(id, expr string, fn func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.entries[id]; ok {
		s.cron.Remove(old)
		delete(s.entries, id)
	}
	eid, err := s.cron.AddFunc(expr, fn)
	if err != nil {
		return err
	}
	s.entries[id] = eid
	return nil
}

// NextRun returns the next scheduled fire time for a cron expression.
func NextRun(expr string, from time.Time) (time.Time, error) {
	p := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	sched, err := p.Parse(strings.TrimSpace(expr))
	if err != nil {
		return time.Time{}, err
	}
	return sched.Next(from), nil
}

// NextRuns returns the next n scheduled trigger timestamps for a 5-field cron expression.
func NextRuns(expr string, from time.Time, n int) ([]time.Time, error) {
	if n <= 0 {
		return nil, nil
	}
	p := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	sched, err := p.Parse(strings.TrimSpace(expr))
	if err != nil {
		return nil, err
	}
	out := make([]time.Time, 0, n)
	cur := from
	for i := 0; i < n; i++ {
		cur = sched.Next(cur)
		out = append(out, cur)
	}
	return out, nil
}

// FormatNextRun formats the next fire time relative to now in concise Chinese/local notation.
func FormatNextRun(expr string, now time.Time) (string, error) {
	next, err := NextRun(expr, now)
	if err != nil {
		return "", err
	}
	sameDay := next.Year() == now.Year() && next.YearDay() == now.YearDay()
	tomorrow := now.AddDate(0, 0, 1)
	isTomorrow := next.Year() == tomorrow.Year() && next.YearDay() == tomorrow.YearDay()
	switch {
	case sameDay:
		return "今天 " + next.Format("15:04"), nil
	case isTomorrow:
		return "明天 " + next.Format("15:04"), nil
	default:
		return next.Format("01-02 15:04"), nil
	}
}

// HumanizeCron converts common 5-field cron expressions into concise human-readable text.
func HumanizeCron(expr string) string {
	expr = strings.TrimSpace(expr)
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return "自定义 Cron"
	}
	minF, hourF, domF, monF, dowF := fields[0], fields[1], fields[2], fields[3], fields[4]
	if minF == "*" && hourF == "*" && domF == "*" && monF == "*" && dowF == "*" {
		return "每分钟"
	}
	if strings.HasPrefix(minF, "*/") && hourF == "*" && domF == "*" && monF == "*" && dowF == "*" {
		return fmt.Sprintf("每 %s 分钟", strings.TrimPrefix(minF, "*/"))
	}
	if hourF == "*" && domF == "*" && monF == "*" && dowF == "*" {
		if minF == "0" {
			return "每小时整点"
		}
		return fmt.Sprintf("每小时第 %s 分", minF)
	}
	if strings.HasPrefix(hourF, "*/") && domF == "*" && monF == "*" && dowF == "*" {
		return fmt.Sprintf("每 %s 小时", strings.TrimPrefix(hourF, "*/"))
	}
	pad2 := func(v string) string {
		if len(v) == 1 {
			return "0" + v
		}
		return v
	}
	isNum := func(v string) bool {
		if v == "" {
			return false
		}
		for _, r := range v {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	if isNum(minF) && isNum(hourF) && domF == "*" && monF == "*" {
		hm := pad2(hourF) + ":" + pad2(minF)
		switch dowF {
		case "*":
			return "每天 " + hm
		case "1-5":
			return "工作日 " + hm
		case "6,0", "0,6":
			return "周末 " + hm
		case "1":
			return "每周一 " + hm
		case "2":
			return "每周二 " + hm
		case "3":
			return "每周三 " + hm
		case "4":
			return "每周四 " + hm
		case "5":
			return "每周五 " + hm
		case "6":
			return "每周六 " + hm
		case "0", "7":
			return "每周日 " + hm
		}
	}
	if isNum(minF) && isNum(hourF) && isNum(domF) && monF == "*" && dowF == "*" {
		return fmt.Sprintf("每月 %s 日 %s:%s", domF, pad2(hourF), pad2(minF))
	}
	return "按 Cron 计划 (" + expr + ")"
}
