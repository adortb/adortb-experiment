package allocator

import (
	"encoding/json"
	"testing"

	"github.com/adortb/adortb-experiment/internal/domain"
)

func makeExp(key string, traffic int, variants []domain.Variant) *domain.Experiment {
	return &domain.Experiment{
		Key:          key,
		TrafficRatio: traffic,
		Variants:     variants,
	}
}

func variants5050() []domain.Variant {
	return []domain.Variant{
		{Name: "control", Weight: 50, Params: json.RawMessage(`{"floor_cpm":1.0}`)},
		{Name: "treatment", Weight: 50, Params: json.RawMessage(`{"floor_cpm":1.5}`)},
	}
}

// TestAssignConsistency 验证同一用户多次分配结果一致
func TestAssignConsistency(t *testing.T) {
	a := New()
	exp := makeExp("test_exp", 100, variants5050())

	first, params := a.Assign("user-123", exp, nil)
	if first == "" {
		t.Fatal("expected variant assignment")
	}

	for i := 0; i < 1000; i++ {
		got, gotParams := a.Assign("user-123", exp, nil)
		if got != first {
			t.Fatalf("inconsistent assignment: got %s want %s", got, first)
		}
		if string(gotParams) != string(params) {
			t.Fatalf("inconsistent params")
		}
	}
}

// TestAssignDistribution 验证10000样本流量分布近似50/50
func TestAssignDistribution(t *testing.T) {
	a := New()
	exp := makeExp("dist_exp", 100, variants5050())

	counts := map[string]int{}
	total := 10000
	for i := 0; i < total; i++ {
		userID := generateUserID(i)
		v, _ := a.Assign(userID, exp, nil)
		if v != "" {
			counts[v]++
		}
	}

	for name, count := range counts {
		ratio := float64(count) / float64(total)
		if ratio < 0.45 || ratio > 0.55 {
			t.Errorf("variant %s distribution out of range: %.2f", name, ratio)
		}
	}
}

// TestTrafficRatio 验证50%流量命中率
func TestTrafficRatio(t *testing.T) {
	a := New()
	exp := makeExp("traffic_exp", 50, variants5050())

	hits := 0
	total := 10000
	for i := 0; i < total; i++ {
		v, _ := a.Assign(generateUserID(i), exp, nil)
		if v != "" {
			hits++
		}
	}

	ratio := float64(hits) / float64(total)
	if ratio < 0.45 || ratio > 0.55 {
		t.Errorf("traffic hit rate out of range: %.2f (expect ~0.50)", ratio)
	}
}

// TestZeroTraffic 零流量不分配
func TestZeroTraffic(t *testing.T) {
	a := New()
	exp := makeExp("zero_exp", 0, variants5050())

	for i := 0; i < 100; i++ {
		v, _ := a.Assign(generateUserID(i), exp, nil)
		if v != "" {
			t.Errorf("expected no assignment for 0 traffic, got %s", v)
		}
	}
}

// TestTargetingMatch 验证 targeting 过滤
func TestTargetingMatch(t *testing.T) {
	a := New()
	exp := makeExp("target_exp", 100, variants5050())
	exp.Targeting = &domain.Targeting{UserTags: []string{"vip"}}

	v, _ := a.Assign("user-1", exp, []string{"vip", "mobile"})
	if v == "" {
		t.Error("vip user should be assigned")
	}

	v, _ = a.Assign("user-2", exp, []string{"mobile"})
	if v != "" {
		t.Error("non-vip user should not be assigned")
	}
}

func generateUserID(i int) string {
	return "user-" + itoa(i)
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	b := make([]byte, 0, 10)
	neg := i < 0
	if neg {
		i = -i
	}
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
