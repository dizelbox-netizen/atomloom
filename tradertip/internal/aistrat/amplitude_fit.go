package aistrat

import "math"

type amplitudeFamily uint8

const (
	amplitudeProfile amplitudeFamily = iota + 1
	amplitudePath
	amplitudeGridSize = 11
)

// A bounded, preregistered diagnostic grid, never an automatic configuration
// change. Zero is excluded because the existing config interprets it as one.
func amplitudeGrid() [amplitudeGridSize]float64 {
	return [amplitudeGridSize]float64{.05, .1, .2, .3, .4, .5, .6, .7, .8, .9, 1}
}

// Preserve the original operation order, including the independent terms,
// clipping and price rounding. No inverse of a clipped price is inferred.
type forecastAmplitude struct {
	profileOverride                bool // active AmpByH masks the global shape_amplitude
	family                         amplitudeFamily
	component, momentum, ema, bias float64
}

func (a forecastAmplitude) price(seed, amp float64) float64 {
	return roundSig(seed * math.Exp(clampF(amp*a.component+a.momentum+a.ema+a.bias, -shapeMaxLog, shapeMaxLog)))
}

type amplitudeSums struct {
	loss                                [amplitudeGridSize]float64
	current, flat, fixed                float64
	points, modeled, sensitive, unknown int
}
type swH struct{ profile, path amplitudeSums }

func (s *amplitudeSums) add(p fBar, seed, actual float64, family amplitudeFamily) {
	err := math.Log(p.close / actual)
	base := math.Log(seed / actual)
	s.points++
	s.current += err * err
	s.flat += base * base
	a := p.amplitude
	if a.family != amplitudeProfile && a.family != amplitudePath || !coreFinite(a.component) || !coreFinite(a.momentum) || !coreFinite(a.ema) || !coreFinite(a.bias) {
		s.unknown++
		s.fixed += err * err
		return
	}
	if a.family != family || family == amplitudeProfile && a.profileOverride {
		s.fixed += err * err
		return
	}
	s.modeled++
	grid := amplitudeGrid()
	if a.price(seed, grid[0]) != a.price(seed, grid[len(grid)-1]) {
		s.sensitive++
	}
	for i, amp := range grid {
		e := math.Log(a.price(seed, amp) / actual)
		s.loss[i] += e * e
	}
}
func (s *amplitudeSums) merge(o amplitudeSums) {
	for i, x := range o.loss {
		s.loss[i] += x
	}
	s.current += o.current
	s.flat += o.flat
	s.fixed += o.fixed
	s.points += o.points
	s.modeled += o.modeled
	s.sensitive += o.sensitive
	s.unknown += o.unknown
}
func (h *swH) add(p fBar, seed, actual float64) {
	h.profile.add(p, seed, actual, amplitudeProfile)
	h.path.add(p, seed, actual, amplitudePath)
}
func (h *swH) merge(o swH) { h.profile.merge(o.profile); h.path.merge(o.path) }

type AmplitudeTrial struct {
	Value   float64 `json:"value"`
	ErrorSq float64 `json:"errorSq"`
	RMSEPct float64 `json:"rmsePct"`
}
type AmplitudeCoordinateFit struct {
	Parameter            string           `json:"parameter"`
	Status               string           `json:"status"`
	Points               int              `json:"points"`
	ModeledPoints        int              `json:"modeledPoints"`
	SensitivePoints      int              `json:"sensitivePoints"`
	UnknownPoints        int              `json:"unknownPoints"`
	Trials               int              `json:"trials"`
	TiedBest             int              `json:"tiedBest"`
	CurrentErrorSq       float64          `json:"currentErrorSq"`
	FlatErrorSq          float64          `json:"flatErrorSq"`
	BestGridAmplitude    float64          `json:"bestGridAmplitude"`
	BestErrorSq          float64          `json:"bestErrorSq"`
	Candidate            *float64         `json:"candidate,omitempty"`
	SkillVsFlat          *float64         `json:"skillVsFlat,omitempty"`
	ImprovementVsCurrent *float64         `json:"improvementVsCurrent,omitempty"`
	Grid                 []AmplitudeTrial `json:"grid"`
}

// Horizon rows describe the same global candidate values. They do not select
// additional horizon-specific parameters or produce an AmpByH recommendation.
type AmplitudeHorizonCoordinate struct {
	Parameter      string           `json:"parameter"`
	Points         int              `json:"points"`
	ModeledPoints  int              `json:"modeledPoints"`
	CurrentErrorSq float64          `json:"currentErrorSq"`
	FlatErrorSq    float64          `json:"flatErrorSq"`
	Grid           []AmplitudeTrial `json:"grid"`
}
type AmplitudeHorizonFit struct {
	ThroughMinutes int                        `json:"throughMinutes"`
	Profile        AmplitudeHorizonCoordinate `json:"profile"`
	Path           AmplitudeHorizonCoordinate `json:"path"`
}

func (s amplitudeSums) describe(parameter string) AmplitudeHorizonCoordinate {
	r := AmplitudeHorizonCoordinate{Parameter: parameter, Points: s.points, ModeledPoints: s.modeled, CurrentErrorSq: s.current, FlatErrorSq: s.flat, Grid: []AmplitudeTrial{}}
	if s.modeled > 0 {
		for i, value := range amplitudeGrid() {
			loss := s.loss[i] + s.fixed
			r.Grid = append(r.Grid, AmplitudeTrial{value, loss, rmsePct(loss, s.points)})
		}
	}
	return r
}

type AmplitudeFitReport struct {
	Version             string                 `json:"version"`
	Scope               string                 `json:"scope"`
	Trials              int                    `json:"trials"`
	Profile             AmplitudeCoordinateFit `json:"profile"`
	Path                AmplitudeCoordinateFit `json:"path"`
	ByHorizon           []AmplitudeHorizonFit  `json:"byHorizon"`
	ValidatedOOS        bool                   `json:"validatedOOS"`
	ExecutionAuthorized bool                   `json:"executionAuthorized"`
	LiveAuthorized      bool                   `json:"liveAuthorized"`
}

func amplitudeTolerance(x float64) float64 { return 1e-12 * math.Max(1, math.Abs(x)) }
func (s amplitudeSums) fit(parameter string) AmplitudeCoordinateFit {
	r := AmplitudeCoordinateFit{Parameter: parameter, Status: "NO_OBSERVATIONS", Points: s.points, ModeledPoints: s.modeled, SensitivePoints: s.sensitive, UnknownPoints: s.unknown, CurrentErrorSq: s.current, FlatErrorSq: s.flat, Grid: []AmplitudeTrial{}}
	if s.points == 0 {
		return r
	}
	r.BestErrorSq = s.current
	r.BestGridAmplitude = 1
	if s.modeled == 0 {
		r.Status = "PARAMETER_UNUSED"
		if s.unknown > 0 {
			r.Status = "MISSING_COMPONENTS"
		}
		return r
	}
	r.Trials = amplitudeGridSize
	best := math.Inf(1)
	for i, amp := range amplitudeGrid() {
		loss := s.loss[i] + s.fixed
		r.Grid = append(r.Grid, AmplitudeTrial{amp, loss, rmsePct(loss, s.points)})
		if loss < best {
			best = loss
			r.BestGridAmplitude = amp
		}
	}
	r.BestErrorSq = best
	for _, trial := range r.Grid {
		if math.Abs(trial.ErrorSq-best) <= amplitudeTolerance(best) {
			r.TiedBest++
		}
	}
	if s.flat > 0 {
		v := 1 - math.Sqrt(best/s.flat)
		r.SkillVsFlat = &v
	}
	if s.current > 0 {
		v := 1 - math.Sqrt(best/s.current)
		r.ImprovementVsCurrent = &v
	}
	switch {
	case s.unknown > 0:
		r.Status = "MISSING_COMPONENTS"
	case s.sensitive == 0:
		r.Status = "NOT_IDENTIFIABLE"
	case r.TiedBest > 1:
		r.Status = "TIED_GRID_MINIMUM"
	case !(best < s.current-amplitudeTolerance(s.current)):
		r.Status = "NO_IMPROVEMENT"
	default:
		r.Status = "POSTHOC_CANDIDATE"
		v := r.BestGridAmplitude
		r.Candidate = &v
	}
	return r
}

func amplitudeFitOf(h []swH) *AmplitudeFitReport {
	var total swH
	r := &AmplitudeFitReport{Version: "amplitude-coordinate-grid-v1", Scope: "POSTHOC_ON_EVALUATED_TARGETS", ByHorizon: []AmplitudeHorizonFit{}}
	edges := []int{swAmpB1, swAmpB2, swAmpB3, 0}
	for i, x := range h {
		total.merge(x)
		edge := 0
		if i < len(edges) {
			edge = edges[i]
		}
		r.ByHorizon = append(r.ByHorizon, AmplitudeHorizonFit{edge, x.profile.describe("shape_amplitude"), x.path.describe("path_amp")})
	}
	r.Profile = total.profile.fit("shape_amplitude")
	r.Path = total.path.fit("path_amp")
	r.Trials = r.Profile.Trials + r.Path.Trials
	return r
}

// Legacy internal projection: profile coordinate only, no rescaling of fixed
// components. Public reports carry the explicit fit status and both families.
func ampOptOf(h []swH) (amp, skill float64) {
	r := amplitudeFitOf(h).Profile
	amp = r.BestGridAmplitude
	if r.SkillVsFlat != nil {
		skill = *r.SkillVsFlat
	} else if r.FlatErrorSq > 0 {
		skill = 1 - math.Sqrt(r.BestErrorSq/r.FlatErrorSq)
	}
	return
}
