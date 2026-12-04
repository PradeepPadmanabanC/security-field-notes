package traffic_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const (
	// Requires: kubectl -n istio-system port-forward svc/prometheus 9090:9090
	defaultPromURL = "http://localhost:9090"

	expectedRPS = 5.0
	tolerance   = 1.0 // accept 4.0 - 6.0 rps
)

// Counts requests seen by productpage's sidecar, coming from the fortio-loadgen workload.
var rpsQuery = `sum(rate(istio_requests_total{
	reporter="destination",
	source_workload="fortio-loadgen",
	destination_service_name="productpage",
	destination_service_namespace="default"
}[1m]))`

type promResponse struct {
	Status string `json:"status"`
	Data   struct {
		Result []struct {
			Value [2]interface{} `json:"value"` // [timestamp, "value"]
		} `json:"result"`
	} `json:"data"`
}

func queryRPS(promURL string) (float64, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(promURL + "/api/v1/query?query=" + url.QueryEscape(rpsQuery))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}

	var pr promResponse
	if err := json.Unmarshal(body, &pr); err != nil {
		return 0, err
	}
	if pr.Status != "success" {
		return 0, fmt.Errorf("prometheus query failed: %s", string(body))
	}
	if len(pr.Data.Result) == 0 {
		return 0, fmt.Errorf("no series returned (is fortio running and Prometheus scraping?)")
	}

	s, ok := pr.Data.Result[0].Value[1].(string)
	if !ok {
		return 0, fmt.Errorf("unexpected value type in response")
	}
	return strconv.ParseFloat(s, 64)
}

func TestTraffic(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Bookinfo Traffic Suite")
}

var _ = Describe("Fortio -> productpage traffic", func() {
	var promURL string

	BeforeEach(func() {
		promURL = os.Getenv("PROM_URL")
		if promURL == "" {
			promURL = defaultPromURL
		}
	})

	It("should send ~5 rps from fortio-loadgen to productpage", func() {
		Eventually(func() (float64, error) {
			return queryRPS(promURL)
		}, "3m", "15s").Should(
			BeNumerically("~", expectedRPS, tolerance),
			"expected about %.1f rps from fortio-loadgen to productpage", expectedRPS,
		)
	})

	It("should keep the rate stable across consecutive samples", func() {
		Consistently(func() (float64, error) {
			return queryRPS(promURL)
		}, "1m", "15s").Should(BeNumerically("~", expectedRPS, tolerance))
	})
})
