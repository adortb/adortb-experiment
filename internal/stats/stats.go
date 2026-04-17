package stats

import (
	"math"
)

// TestResult 显著性检验结果
type TestResult struct {
	PValue   float64
	CI       [2]float64 // [lower, upper]
	Stat     float64    // z 或 t 统计量
	Reject   bool       // 是否拒绝原假设（p < alpha）
}

// TwoProportionZTest 两比例 z 检验（用于 CTR、转化率等）
// c1,c2: 事件数；n1,n2: 样本量；alpha: 显著性水平（如 0.05）
func TwoProportionZTest(c1, n1, c2, n2 int64, alpha float64) TestResult {
	if n1 == 0 || n2 == 0 {
		return TestResult{}
	}

	p1 := float64(c1) / float64(n1)
	p2 := float64(c2) / float64(n2)
	pPool := float64(c1+c2) / float64(n1+n2)

	se := math.Sqrt(pPool * (1 - pPool) * (1/float64(n1) + 1/float64(n2)))
	if se == 0 {
		return TestResult{}
	}

	z := (p1 - p2) / se
	pValue := 2 * (1 - stdNormCDF(math.Abs(z)))

	// 95% CI of difference using unpooled SE
	seUnpooled := math.Sqrt(p1*(1-p1)/float64(n1) + p2*(1-p2)/float64(n2))
	zCrit := criticalZ(alpha)
	diff := p1 - p2
	ci := [2]float64{diff - zCrit*seUnpooled, diff + zCrit*seUnpooled}

	return TestResult{
		PValue: pValue,
		CI:     ci,
		Stat:   z,
		Reject: pValue < alpha,
	}
}

// WelchTTest Welch t 检验（用于 eCPM、收入等连续指标）
// mean1,std1,n1: 组1的均值/标准差/样本量
func WelchTTest(mean1, std1 float64, n1 int64, mean2, std2 float64, n2 int64, alpha float64) TestResult {
	if n1 < 2 || n2 < 2 {
		return TestResult{}
	}

	s1sq := std1 * std1 / float64(n1)
	s2sq := std2 * std2 / float64(n2)
	se := math.Sqrt(s1sq + s2sq)
	if se == 0 {
		return TestResult{}
	}

	t := (mean1 - mean2) / se

	// Welch–Satterthwaite 自由度
	df := (s1sq + s2sq) * (s1sq + s2sq) /
		(s1sq*s1sq/float64(n1-1) + s2sq*s2sq/float64(n2-1))

	pValue := 2 * tDistCDFComplementary(math.Abs(t), df)

	// CI
	tCrit := tCritical(alpha, df)
	diff := mean1 - mean2
	ci := [2]float64{diff - tCrit*se, diff + tCrit*se}

	return TestResult{
		PValue: pValue,
		CI:     ci,
		Stat:   t,
		Reject: pValue < alpha,
	}
}

// MinimumSampleSize 估算最小样本量（每组）
// effect: 最小可检测效应量（proportion差异）；alpha: 显著性；power: 检验功效（如 0.8）
// MinimumSampleSize 估算最小样本量（每组）
// 公式：n = 2*(z_α+z_β)²*p*(1-p) / Δ²，假设 p=0.5 时 p*(1-p)=0.25
func MinimumSampleSize(effect, alpha, power float64) int64 {
	z_alpha := criticalZ(alpha)
	z_beta := criticalZ(2 * (1 - power))
	// 假设 proportion p≈0.5，p*(1-p)=0.25
	n := 2 * math.Pow(z_alpha+z_beta, 2) * 0.25 / (effect * effect)
	return int64(math.Ceil(n))
}

// --- 数学辅助函数 ---

// stdNormCDF 标准正态分布 CDF（使用 erf 近似）
func stdNormCDF(x float64) float64 {
	return 0.5 * (1 + math.Erf(x/math.Sqrt2))
}

// criticalZ 双尾 z 临界值
func criticalZ(alpha float64) float64 {
	// 二分法反查 z
	return normInvCDF(1 - alpha/2)
}

// normInvCDF 标准正态分布逆函数（Beasley-Springer-Moro 近似）
func normInvCDF(p float64) float64 {
	if p <= 0 {
		return math.Inf(-1)
	}
	if p >= 1 {
		return math.Inf(1)
	}

	a := []float64{-3.969683028665376e+01, 2.209460984245205e+02,
		-2.759285104469687e+02, 1.383577518672690e+02,
		-3.066479806614716e+01, 2.506628277459239e+00}
	b := []float64{-5.447609879822406e+01, 1.615858368580409e+02,
		-1.556989798598866e+02, 6.680131188771972e+01, -1.328068155288572e+01}
	c := []float64{-7.784894002430293e-03, -3.223964580411365e-01,
		-2.400758277161838e+00, -2.549732539343734e+00,
		4.374664141464968e+00, 2.938163982698783e+00}
	d := []float64{7.784695709041462e-03, 3.224671290700398e-01,
		2.445134137142996e+00, 3.754408661907416e+00}

	pLow := 0.02425
	pHigh := 1 - pLow

	var q, r float64
	if pLow <= p && p <= pHigh {
		q = p - 0.5
		r = q * q
		return (((((a[0]*r+a[1])*r+a[2])*r+a[3])*r+a[4])*r+a[5]) * q /
			(((((b[0]*r+b[1])*r+b[2])*r+b[3])*r+b[4])*r+1)
	} else if 0 < p && p < pLow {
		q = math.Sqrt(-2 * math.Log(p))
		return (((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q+c[5]) /
			((((d[0]*q+d[1])*q+d[2])*q+d[3])*q+1)
	}
	q = math.Sqrt(-2 * math.Log(1-p))
	return -(((((c[0]*q+c[1])*q+c[2])*q+c[3])*q+c[4])*q+c[5]) /
		((((d[0]*q+d[1])*q+d[2])*q+d[3])*q+1)
}

// tDistCDFComplementary t分布单尾补充概率（近似）
// 使用不完全贝塔函数近似
func tDistCDFComplementary(t, df float64) float64 {
	x := df / (df + t*t)
	return 0.5 * regularizedIncompleteBeta(df/2, 0.5, x)
}

// tCritical t分布双尾临界值（二分法）
func tCritical(alpha, df float64) float64 {
	target := 1 - alpha/2
	lo, hi := 0.0, 100.0
	for i := 0; i < 100; i++ {
		mid := (lo + hi) / 2
		if 1-tDistCDFComplementary(mid, df) < target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

// regularizedIncompleteBeta 正则化不完全 Beta 函数（连分数展开）
func regularizedIncompleteBeta(a, b, x float64) float64 {
	if x < 0 || x > 1 {
		return 0
	}
	if x == 0 {
		return 0
	}
	if x == 1 {
		return 1
	}

	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	lab, _ := math.Lgamma(a + b)
	lbeta := la + lb - lab
	front := math.Exp(math.Log(x)*a+math.Log(1-x)*b-lbeta) / a

	// Lentz 连分数
	cf := betaCF(a, b, x)
	return front * cf
}

func betaCF(a, b, x float64) float64 {
	const maxIter = 200
	const eps = 3e-7

	qab := a + b
	qap := a + 1
	qam := a - 1
	c := 1.0
	d := 1 - qab*x/qap
	if math.Abs(d) < 1e-30 {
		d = 1e-30
	}
	d = 1 / d
	h := d

	for m := 1; m <= maxIter; m++ {
		m2 := 2 * float64(m)
		aa := float64(m) * (b - float64(m)) * x / ((qam + m2) * (a + m2))
		d = 1 + aa*d
		if math.Abs(d) < 1e-30 {
			d = 1e-30
		}
		c = 1 + aa/c
		if math.Abs(c) < 1e-30 {
			c = 1e-30
		}
		d = 1 / d
		h *= d * c

		aa = -(a + float64(m)) * (qab + float64(m)) * x / ((a + m2) * (qap + m2))
		d = 1 + aa*d
		if math.Abs(d) < 1e-30 {
			d = 1e-30
		}
		c = 1 + aa/c
		if math.Abs(c) < 1e-30 {
			c = 1e-30
		}
		d = 1 / d
		delta := d * c
		h *= delta

		if math.Abs(delta-1) < eps {
			break
		}
	}
	return h
}
