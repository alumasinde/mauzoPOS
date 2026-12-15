package httpx

import "time"

// Business-day boundaries for date filters. Tenants trade in East Africa
// Time (the apps format every timestamp in Africa/Nairobi), so a
// ?from/?to/?since/?until date means that Nairobi calendar day - not a UTC
// day. Timestamps are stored in UTC, so the day bounds are parsed in EAT
// and reach the query as plain instants.
var bizLoc = func() *time.Location {
	l, err := time.LoadLocation("Africa/Nairobi")
	if err != nil {
		return time.FixedZone("EAT", 3*60*60)
	}
	return l
}()

// ParseDay parses v (YYYY-MM-DD) as the start of that business-local day.
func ParseDay(v string) (time.Time, error) {
	return time.ParseInLocation("2006-01-02", v, bizLoc)
}
