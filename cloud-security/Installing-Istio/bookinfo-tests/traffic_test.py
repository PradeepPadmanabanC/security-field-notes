import os
import time

import pytest
import requests

# Requires: kubectl -n istio-system port-forward svc/prometheus 9090:9090
PROM_URL = os.getenv("PROM_URL", "http://localhost:9090")

EXPECTED_RPS = 5.0
TOLERANCE = 1.0  # accept 4.0 - 6.0 rps

# Requests seen by productpage's sidecar, coming from the fortio-loadgen workload.
RPS_QUERY = (
    'sum(rate(istio_requests_total{'
    'reporter="destination",'
    'source_workload="fortio-loadgen",'
    'destination_service_name="productpage",'
    'destination_service_namespace="default"'
    '}[1m]))'
)


def query_rps() -> float:
    resp = requests.get(
        f"{PROM_URL}/api/v1/query", params={"query": RPS_QUERY}, timeout=10
    )
    resp.raise_for_status()
    body = resp.json()
    if body["status"] != "success":
        raise RuntimeError(f"prometheus query failed: {body}")
    result = body["data"]["result"]
    if not result:
        raise LookupError(
            "no series returned (is fortio running and Prometheus scraping?)"
        )
    return float(result[0]["value"][1])


def in_band(value: float) -> bool:
    return abs(value - EXPECTED_RPS) <= TOLERANCE


def test_fortio_sends_about_5_rps_to_productpage():
    """Like Gomega's Eventually: poll until the rate is in range or time out."""
    timeout, interval = 180, 15
    deadline = time.monotonic() + timeout
    last = "no sample taken"

    while time.monotonic() < deadline:
        try:
            value = query_rps()
            last = value
            if in_band(value):
                return
        except (LookupError, requests.RequestException) as e:
            last = e
        time.sleep(interval)

    pytest.fail(
        f"expected ~{EXPECTED_RPS} rps (+/-{TOLERANCE}) from fortio-loadgen "
        f"to productpage within {timeout}s, last result: {last}"
    )


def test_rate_is_stable_across_consecutive_samples():
    """Like Gomega's Consistently: every sample over 1 minute must be in range."""
    duration, interval = 60, 15
    deadline = time.monotonic() + duration

    while True:
        value = query_rps()
        assert in_band(value), (
            f"rate {value:.2f} rps left the {EXPECTED_RPS}+/-{TOLERANCE} band"
        )
        if time.monotonic() + interval > deadline:
            break
        time.sleep(interval)
