package outbox

import (
	"fmt"
	"strings"
	"time"

	"github.com/fractalmind-labs/fractalmind-os/runtime/fractalbot/internal/configv2"
)

// ReleaseAt is when a non-urgent notification may be sent. The zero time
// means it is not inside a matching quiet window. When several windows match,
// the latest end wins so the notification waits for all of them. Urgent
// notifications do not call this.
func ReleaseAt(now time.Time, windows []configv2.QuietWindow, fallbackTZ, channel, agent string) (time.Time, error) {
	if now.IsZero() {
		now = time.Now()
	}
	var latest time.Time
	matched := false
	for _, window := range windows {
		if !windowMatches(window, channel, agent) {
			continue
		}
		end, inside, err := windowEnd(now, window, fallbackTZ)
		if err != nil {
			return time.Time{}, err
		}
		if !inside {
			continue
		}
		if !matched || end.After(latest) {
			latest = end
			matched = true
		}
	}
	if !matched {
		return time.Time{}, nil
	}
	return latest.UTC(), nil
}

// UseQueue decides whether this send is queued. The default is the synchronous
// channel path. async, delivery_mode outbox, or a configuration mode of outbox
// selects the queue. delivery_mode sync keeps the synchronous path unless async
// is also set, which is rejected.
func UseQueue(configMode string, async bool, requestMode string) (bool, error) {
	configMode = strings.ToLower(strings.TrimSpace(configMode))
	requestMode = strings.ToLower(strings.TrimSpace(requestMode))
	switch requestMode {
	case "", configv2.DeliverySync, configv2.DeliveryOutbox:
	default:
		return false, fmt.Errorf("delivery_mode must be sync or outbox")
	}
	if async && requestMode == configv2.DeliverySync {
		return false, fmt.Errorf("async conflicts with delivery_mode sync")
	}
	if async || requestMode == configv2.DeliveryOutbox {
		return true, nil
	}
	if requestMode == configv2.DeliverySync {
		return false, nil
	}
	return configMode == configv2.DeliveryOutbox, nil
}

func windowMatches(window configv2.QuietWindow, channel, agent string) bool {
	wantChannel := strings.TrimSpace(window.Channel)
	wantAgent := strings.TrimSpace(window.Agent)
	if wantChannel != "" && !channelMatch(wantChannel, channel) {
		return false
	}
	if wantAgent != "" && wantAgent != strings.TrimSpace(agent) {
		return false
	}
	return true
}

func channelMatch(pattern, channel string) bool {
	pt, pn, ph := splitChannel(pattern)
	ct, cn, ch := splitChannel(channel)
	if pt == "" || ct == "" || pt != ct {
		return false
	}
	if !ph {
		return true
	}
	// A named Feishu rule (for example feishu.xiaoyi) must not apply to a bare
	// channel. That would silently hold messages for another Feishu bot. Other
	// channel types currently have one active instance, so their existing
	// type-level matching remains backward compatible.
	if !ch {
		return pt != "feishu"
	}
	return pn == cn
}

func splitChannel(value string) (typ, name string, hasName bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, "/", ".")
	typ, name, hasName = strings.Cut(value, ".")
	return typ, name, hasName
}

func windowEnd(now time.Time, window configv2.QuietWindow, fallbackTZ string) (time.Time, bool, error) {
	startH, startM, err := configv2.ParseClock(window.Start)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("quiet hours start: %w", err)
	}
	endH, endM, err := configv2.ParseClock(window.End)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("quiet hours end: %w", err)
	}
	if startH == endH && startM == endM {
		return time.Time{}, false, fmt.Errorf("quiet hours start and end must differ")
	}
	tz := strings.TrimSpace(window.Timezone)
	if tz == "" {
		tz = strings.TrimSpace(fallbackTZ)
	}
	if tz == "" {
		tz = "Local"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("quiet hours timezone: %w", err)
	}
	local := now.In(loc)
	cur := local.Hour()*60 + local.Minute()
	start := startH*60 + startM
	end := endH*60 + endM
	var endLocal time.Time
	inside := false
	year, month, day := local.Date()
	if start < end {
		inside = cur >= start && cur < end
		endLocal = time.Date(year, month, day, endH, endM, 0, 0, loc)
	} else {
		inside = cur >= start || cur < end
		if cur >= start {
			next := local.AddDate(0, 0, 1)
			endLocal = time.Date(next.Year(), next.Month(), next.Day(), endH, endM, 0, 0, loc)
		} else {
			endLocal = time.Date(year, month, day, endH, endM, 0, 0, loc)
		}
	}
	if !inside {
		return time.Time{}, false, nil
	}
	return endLocal, true, nil
}
