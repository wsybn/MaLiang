package costs

type Rates struct{ Input, Output, CacheRead, CacheWrite float64 }
type Usage struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
	Total      int64 `json:"total"`
}

func (u *Usage) Add(d Usage) {
	u.Input += d.Input
	u.Output += d.Output
	u.CacheRead += d.CacheRead
	u.CacheWrite += d.CacheWrite
	u.Total += d.Total
}
func (u Usage) Cost(apiName string) *float64 {
	r, ok := rates[apiName]
	if !ok {
		return nil
	}
	dollars := (float64(u.Input)*r.Input + float64(u.Output)*r.Output + float64(u.CacheRead)*r.CacheRead + float64(u.CacheWrite)*r.CacheWrite) / 1e6
	return &dollars
}

func (u Usage) CacheHitPercent() float64 {
	total := u.Input + u.CacheRead + u.CacheWrite
	if total == 0 {
		return 0
	}
	return float64(u.CacheRead) / float64(total) * 100
}
