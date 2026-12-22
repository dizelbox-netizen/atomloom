package std

import (
	"math/big"

	al "github.com/dizelbox-netizen/atomloom"
)

const (
	bivariateMaxRows       = 8192
	bivariateFieldBytes    = 256
	bivariateRationalBytes = 128
)

type bivariateIntMoments struct {
	n, sx, sy, sxx, sxy big.Int
}

func registerBivariateInt(r *al.Registry) error {
	if e := add(r, "metrics.covariance_int", al.Ports{"rows": al.Records, "x": al.String, "y": al.String, "mode": al.String}, al.Object, bivariateIntCovariance); e != nil {
		return e
	}
	if e := add(r, "metrics.linear_fit_int", al.Ports{"rows": al.Records, "x": al.String, "y": al.String}, al.Object, bivariateIntFit); e != nil {
		return e
	}
	return registerTheilSenSlope(r)
}

func collectBivariateInt(in al.Inputs) (bivariateIntMoments, error) {
	var m bivariateIntMoments
	rows := in["rows"].([]any)
	if len(rows) > bivariateMaxRows {
		return m, al.Reject(al.Limit)
	}
	x, y := in["x"].(string), in["y"].(string)
	if x == "" || y == "" || len(rows) == 0 {
		return m, al.Reject(al.Invalid)
	}
	if len(x) > bivariateFieldBytes || len(y) > bivariateFieldBytes {
		return m, al.Reject(al.Limit)
	}
	m.n.SetInt64(int64(len(rows)))
	var a, b, term big.Int
	for _, value := range rows {
		row := value.(al.Inputs)
		u, uOK := row[x].(int64)
		v, vOK := row[y].(int64)
		if !uOK || !vOK {
			return bivariateIntMoments{}, al.Reject(al.Invalid)
		}
		a.SetInt64(u)
		b.SetInt64(v)
		m.sx.Add(&m.sx, &a)
		m.sy.Add(&m.sy, &b)
		m.sxx.Add(&m.sxx, term.Mul(&a, &a))
		m.sxy.Add(&m.sxy, term.Mul(&a, &b))
	}
	return m, nil
}

func (m *bivariateIntMoments) centered(product, a, b *big.Int) *big.Int {
	var correction big.Int
	value := new(big.Int).Mul(&m.n, product)
	return value.Sub(value, correction.Mul(a, b))
}

func bivariateIntRational(a, b *big.Int) (al.Inputs, error) {
	if b.Sign() <= 0 {
		return nil, al.Reject(al.Invalid)
	}
	var r big.Rat
	r.SetFrac(a, b)
	n, d := r.Num().String(), r.Denom().String()
	if len(n) > bivariateRationalBytes || len(d) > bivariateRationalBytes {
		return nil, al.Reject(al.Limit)
	}
	return al.Inputs{"numerator": n, "denominator": d}, nil
}

func bivariateIntCovariance(in al.Inputs) (any, error) {
	mode := in["mode"].(string)
	if mode != "sample" && mode != "population" {
		return nil, al.Reject(al.Invalid)
	}
	m, e := collectBivariateInt(in)
	if e != nil {
		return nil, e
	}
	// If C = n*sum(x*y) - sum(x)*sum(y), covariance is C/n²
	// for a population, or C/(n*(n-1)) for a sample.
	var den big.Int
	if mode == "sample" {
		den.Sub(&m.n, big.NewInt(1))
		den.Mul(&den, &m.n)
	} else {
		den.Mul(&m.n, &m.n)
	}
	return bivariateIntRational(m.centered(&m.sxy, &m.sx, &m.sy), &den)
}

func bivariateIntFit(in al.Inputs) (any, error) {
	m, e := collectBivariateInt(in)
	if e != nil {
		return nil, e
	}
	if m.n.Int64() < 2 {
		return nil, al.Reject(al.Invalid)
	}
	c := m.centered(&m.sxy, &m.sx, &m.sy)
	d := m.centered(&m.sxx, &m.sx, &m.sx)
	slope, e := bivariateIntRational(c, d)
	if e != nil {
		return nil, e
	}
	// Intercept = mean(y) - slope*mean(x).
	var interceptNum, interceptDen, correction big.Int
	interceptNum.Mul(&m.sy, d)
	interceptNum.Sub(&interceptNum, correction.Mul(c, &m.sx))
	interceptDen.Mul(&m.n, d)
	intercept, e := bivariateIntRational(&interceptNum, &interceptDen)
	if e != nil {
		return nil, e
	}
	return al.Inputs{"count": m.n.Int64(), "slope": slope, "intercept": intercept}, nil
}
