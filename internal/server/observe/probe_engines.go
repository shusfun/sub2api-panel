package observe

import (
	"errors"
	"strings"
)

// ErrProbeMovedToGate indicates active probing must run locally on the site Gate.
var ErrProbeMovedToGate = errors.New("主动探测已迁移至站点 Gate 本机执行，中控台不再直连上游网关")

func modelsAlign(requested, predicted string) bool {
	r := strings.ToLower(strings.TrimSpace(requested))
	p := strings.ToLower(strings.TrimSpace(predicted))
	if r == "" || p == "" || strings.Contains(r, p) || strings.Contains(p, r) {
		return true
	}
	norm := strings.NewReplacer("-", "", ".", "", "_", "")
	rn, pn := norm.Replace(r), norm.Replace(p)
	return strings.Contains(rn, pn) || strings.Contains(pn, rn)
}
