package render

import (
	"fmt"
	"regexp"

	"bind9-manager/internal/store"
)

// BIND refuses min-cache-ttl and min-ncache-ttl above 90 seconds.
const maxMinCacheTTL = 90

var cacheSizeRe = regexp.MustCompile(`^(unlimited|default|\d{1,3}%|\d+[kKmMgG]?)$`)

// ValidateCache checks cache settings against BIND's limits.
func ValidateCache(c store.CacheSettings) error {
	if c.MinCacheTTL > maxMinCacheTTL {
		return fmt.Errorf("minimum cache TTL cannot exceed %d seconds (BIND limit)", maxMinCacheTTL)
	}
	if c.MinNCacheTTL > maxMinCacheTTL {
		return fmt.Errorf("minimum negative cache TTL cannot exceed %d seconds (BIND limit)", maxMinCacheTTL)
	}
	if c.MaxCacheTTL < c.MinCacheTTL {
		return fmt.Errorf("maximum cache TTL must be at least the minimum")
	}
	if c.MaxNCacheTTL < c.MinNCacheTTL {
		return fmt.Errorf("maximum negative cache TTL must be at least the minimum")
	}
	if c.MaxNCacheTTL > 604800 {
		return fmt.Errorf("maximum negative cache TTL cannot exceed 7 days")
	}
	if !cacheSizeRe.MatchString(c.MaxCacheSize) {
		return fmt.Errorf("cache size must be a number with optional k/m/g suffix, a percentage, default or unlimited")
	}
	return nil
}
