package agy

import (
	"math"
	"strings"

	"github.com/juanrubio/trailmark/internal/model"
)

type stepUsage struct {
	input     *int64
	cacheRead *int64
	output    *int64
}

type metadataReader struct {
	usage             map[int]stepUsage
	unidentifiedUsage bool
}

func addUnique(values *[]string, value string) {
	if value == "" {
		return
	}
	for _, v := range *values {
		if v == value {
			return
		}
	}
	*values = append(*values, value)
}

func validCount(v *int64) *int64 {
	if v == nil || *v < 0 {
		return nil
	}
	n := *v
	return &n
}

func (r *metadataReader) read(s *model.Session, rec record) {
	switch rec.Type {
	case "USER_INPUT":
		s.Metadata.Outcome = model.TurnOutcome{Status: "unfinished"}
	case "PLANNER_RESPONSE":
		addUnique(&s.Metadata.Models, rec.Model)
		r.recordUsage(rec)
		switch {
		case rec.Status == "ERROR" || strings.TrimSpace(rec.Error) != "":
			s.Metadata.Outcome = model.TurnOutcome{Status: "error"}
		case rec.Status == "DONE" && len(rec.ToolCalls) == 0 && strings.TrimSpace(rec.Content) != "":
			s.Metadata.Outcome = model.TurnOutcome{Status: "completed"}
		default:
			s.Metadata.Outcome = model.TurnOutcome{Status: "unfinished"}
		}
	case "GENERIC":
		if rec.Status == "ERROR" || rec.Status == "INVALID" || strings.TrimSpace(rec.Error) != "" {
			s.Metadata.Outcome = model.TurnOutcome{Status: "error"}
		} else {
			s.Metadata.Outcome = model.TurnOutcome{Status: "unfinished"}
		}
	case "ERROR_MESSAGE":
		s.Metadata.Outcome = model.TurnOutcome{Status: "error"}
	}
}

func (r *metadataReader) recordUsage(rec record) {
	in := validCount(rec.InputTokens)
	cache := validCount(rec.CacheReadTokens)
	out := validCount(rec.OutputTokens)
	if in == nil && cache == nil && out == nil {
		return
	}
	if rec.StepIndex == nil {
		r.unidentifiedUsage = true
		return
	}
	if r.usage == nil {
		r.usage = map[int]stepUsage{}
	}
	// Repeated snapshots for the same step_index replace rather than sum.
	prev := r.usage[*rec.StepIndex]
	if in != nil {
		prev.input = in
	}
	if cache != nil {
		prev.cacheRead = cache
	}
	if out != nil {
		prev.output = out
	}
	r.usage[*rec.StepIndex] = prev
}

func (r *metadataReader) finish(s *model.Session) {
	if r.unidentifiedUsage {
		s.Metadata.Tokens = model.TokenUsage{Scope: "Recorded usage lacks step identity; complete totals unknown"}
		return
	}
	if len(r.usage) == 0 {
		return
	}
	sumField := func(pick func(stepUsage) *int64) *int64 {
		var total int64
		for _, u := range r.usage {
			n := pick(u)
			if n == nil {
				return nil
			}
			if *n > math.MaxInt64-total {
				return nil
			}
			total += *n
		}
		return &total
	}
	usage := model.TokenUsage{
		UncachedInput: sumField(func(u stepUsage) *int64 { return u.input }),
		CacheRead:     sumField(func(u stepUsage) *int64 { return u.cacheRead }),
		Output:        sumField(func(u stepUsage) *int64 { return u.output }),
		Scope:         "Recorded planner-response totals; input includes cache reads (cache writes not separately recorded)",
	}
	if s.ParentID != "" {
		usage.Scope += "; may include inherited parent usage"
	}
	if usage.UncachedInput != nil && usage.CacheRead != nil {
		if *usage.CacheRead <= math.MaxInt64-*usage.UncachedInput {
			total := *usage.UncachedInput + *usage.CacheRead
			usage.Input = &total
		}
	}
	s.Metadata.Tokens = usage
}
