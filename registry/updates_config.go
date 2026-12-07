// @facet: delivery/distribution/core-updates
// @facet-role: config
package facet

import (
	"fmt"
	"time"
)

type UpdatesConfig struct {
	Check    bool   `yaml:"check"`
	Interval string `yaml:"interval"`
}

func (c UpdatesConfig) validate() error {
	if c.Interval == "" {
		return nil
	}
	if interval, err := time.ParseDuration(c.Interval); err != nil || interval <= 0 {
		return fmt.Errorf("updates.interval %q must be a positive duration such as 24h", c.Interval)
	}
	return nil
}

// CheckInterval is zero when automatic Core release checks are disabled.
func (c UpdatesConfig) CheckInterval() time.Duration {
	if !c.Check {
		return 0
	}
	if c.Interval == "" {
		return 24 * time.Hour
	}
	interval, _ := time.ParseDuration(c.Interval)
	return interval
}
