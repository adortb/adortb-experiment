package stats

import (
	"math"
	"testing"
)

func TestTwoProportionZTest_Significant(t *testing.T) {
	// control: 1000/10000=10%, treatment: 1200/10000=12%，应显著
	result := TwoProportionZTest(1000, 10000, 1200, 10000, 0.05)
	if result.PValue >= 0.05 {
		t.Errorf("expected significant result, p=%.4f", result.PValue)
	}
	if !result.Reject {
		t.Error("expected reject null hypothesis")
	}
	if result.CI[0] >= result.CI[1] {
		t.Error("CI lower should be less than upper")
	}
}

func TestTwoProportionZTest_NotSignificant(t *testing.T) {
	// 几乎相同的比例，不显著
	result := TwoProportionZTest(500, 5000, 502, 5000, 0.05)
	if result.PValue < 0.05 {
		t.Errorf("expected not significant, p=%.4f", result.PValue)
	}
	if result.Reject {
		t.Error("expected not reject null hypothesis")
	}
}

func TestTwoProportionZTest_ZeroSample(t *testing.T) {
	result := TwoProportionZTest(100, 0, 100, 1000, 0.05)
	if result.PValue != 0 && result.Stat != 0 {
		t.Error("expected zero result for zero sample")
	}
}

func TestWelchTTest_Significant(t *testing.T) {
	// 均值差异明显，应显著
	result := WelchTTest(2.0, 0.5, 1000, 2.5, 0.5, 1000, 0.05)
	if result.PValue >= 0.05 {
		t.Errorf("expected significant, p=%.6f", result.PValue)
	}
	if !result.Reject {
		t.Error("expected reject")
	}
}

func TestWelchTTest_NotSignificant(t *testing.T) {
	// 均值差异极小
	result := WelchTTest(2.0, 1.0, 100, 2.05, 1.0, 100, 0.05)
	if result.PValue < 0.05 {
		t.Errorf("expected not significant, p=%.4f", result.PValue)
	}
}

func TestWelchTTest_SmallSample(t *testing.T) {
	// n < 2 应返回空结果
	result := WelchTTest(2.0, 0.5, 1, 2.5, 0.5, 1000, 0.05)
	if result.PValue != 0 {
		t.Error("expected empty result for small sample")
	}
}

func TestMinimumSampleSize(t *testing.T) {
	// 经典参数：effect=0.05, alpha=0.05, power=0.8 → ~1571 per group
	n := MinimumSampleSize(0.05, 0.05, 0.8)
	if n < 1000 || n > 3000 {
		t.Errorf("sample size out of expected range: %d", n)
	}
}

func TestNormInvCDF(t *testing.T) {
	// z(0.975) ≈ 1.96
	z := normInvCDF(0.975)
	if math.Abs(z-1.96) > 0.01 {
		t.Errorf("z(0.975) expected ~1.96, got %.4f", z)
	}
}

func TestCISymmetry(t *testing.T) {
	// 相同样本量时 CI 应关于 0 对称
	result := TwoProportionZTest(500, 5000, 500, 5000, 0.05)
	if math.Abs(result.CI[0]+result.CI[1]) > 1e-10 {
		t.Errorf("CI should be symmetric around 0 for equal proportions: [%.6f, %.6f]",
			result.CI[0], result.CI[1])
	}
}
