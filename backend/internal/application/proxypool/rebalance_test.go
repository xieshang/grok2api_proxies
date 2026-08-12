package proxypool

import "testing"

func TestNodePreferenceScore_StableBeatsUnstable(t *testing.T) {
	stable := relationalProxyPoolNode{
		ID: 1, Healthy: true, TestLatencyMS: 200, TestHistoryJSON: "[180,190,200,210]",
	}
	flaky := relationalProxyPoolNode{
		ID: 2, Healthy: true, TestLatencyMS: 150, ConsecutiveFailures: 0, TestHistoryJSON: "[120,-1,140,-1]",
	}
	down := relationalProxyPoolNode{
		ID: 3, Healthy: false, ConsecutiveFailures: 2, TestLatencyMS: 0, TestHistoryJSON: "[-1,-1]",
	}
	slow := relationalProxyPoolNode{
		ID: 4, Healthy: true, TestLatencyMS: 5000, TestHistoryJSON: "[4800,5000]",
	}

	maxLat := 3000
	if nodePreferenceScore(stable, maxLat) <= nodePreferenceScore(flaky, maxLat) {
		t.Fatalf("stable score=%d should beat flaky score=%d", nodePreferenceScore(stable, maxLat), nodePreferenceScore(flaky, maxLat))
	}
	if nodePreferenceScore(flaky, maxLat) <= nodePreferenceScore(down, maxLat) {
		t.Fatalf("flaky score=%d should beat down score=%d", nodePreferenceScore(flaky, maxLat), nodePreferenceScore(down, maxLat))
	}
	if nodePreferenceScore(stable, maxLat) <= nodePreferenceScore(slow, maxLat) {
		t.Fatalf("stable score=%d should beat slow score=%d", nodePreferenceScore(stable, maxLat), nodePreferenceScore(slow, maxLat))
	}
}

func TestPreferredFrontNeedsRebalance(t *testing.T) {
	// 5 nodes, preferred window 3: front has unstable, back has stable → need rebalance.
	rows := []relationalProxyPoolNode{
		{ID: 1, Port: 24000, Healthy: false, ConsecutiveFailures: 2, TestHistoryJSON: "[-1,-1]"},
		{ID: 2, Port: 24001, Healthy: true, TestLatencyMS: 800, TestHistoryJSON: "[800]"},
		{ID: 3, Port: 24002, Healthy: true, TestLatencyMS: 900, TestHistoryJSON: "[900]"},
		{ID: 4, Port: 24003, Healthy: true, TestLatencyMS: 100, TestHistoryJSON: "[100,110,120]"},
		{ID: 5, Port: 24004, Healthy: true, TestLatencyMS: 120, TestHistoryJSON: "[120,130]"},
	}
	if !preferredFrontNeedsRebalance(rows, 3, 3000) {
		t.Fatal("expected rebalance when unstable occupies front slots")
	}

	// Already ideal: best three first.
	ideal := []relationalProxyPoolNode{
		{ID: 4, Port: 24000, Healthy: true, TestLatencyMS: 100, TestHistoryJSON: "[100]"},
		{ID: 5, Port: 24001, Healthy: true, TestLatencyMS: 120, TestHistoryJSON: "[120]"},
		{ID: 2, Port: 24002, Healthy: true, TestLatencyMS: 800, TestHistoryJSON: "[800]"},
		{ID: 3, Port: 24003, Healthy: true, TestLatencyMS: 900, TestHistoryJSON: "[900]"},
		{ID: 1, Port: 24004, Healthy: false, ConsecutiveFailures: 2, TestHistoryJSON: "[-1]"},
	}
	if preferredFrontNeedsRebalance(ideal, 3, 3000) {
		t.Fatal("ideal front should not rebalance")
	}

	if preferredFrontNeedsRebalance(rows, 10, 3000) {
		t.Fatal("pool smaller/equal to slots should not rebalance")
	}
}
