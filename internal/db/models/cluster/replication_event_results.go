// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"regexp"
	"strings"
)

type ReplicationEventTargetResult struct {
	NodeID    string `json:"nodeId"`
	Succeeded bool   `json:"succeeded"`
	Detail    string `json:"detail,omitempty"`
}

var replicationTargetAttemptLine = regexp.MustCompile(`^\[target=([^\]]+)\]\s+replication_target_attempt_(succeeded|failed)(?::\s*(.*))?$`)

const replicationTargetResultDetailMax = 512

func ReplicationEventTargetResults(output string) []ReplicationEventTargetResult {
	if !strings.Contains(output, "[target=") {
		return nil
	}
	results := make([]ReplicationEventTargetResult, 0)
	index := make(map[string]int)
	for _, line := range strings.Split(output, "\n") {
		match := replicationTargetAttemptLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		detail := strings.TrimSpace(match[3])
		if len(detail) > replicationTargetResultDetailMax {
			detail = detail[:replicationTargetResultDetailMax]
		}
		result := ReplicationEventTargetResult{NodeID: match[1], Succeeded: match[2] == "succeeded", Detail: detail}
		if at, seen := index[match[1]]; seen {
			results[at] = result
			continue
		}
		index[match[1]] = len(results)
		results = append(results, result)
	}
	return results
}

func (event *ReplicationEvent) ParseTargetResults() {
	event.TargetResults = ReplicationEventTargetResults(event.Output)
}

func (event *ReplicationEvent) SummarizeOutput() {
	event.ParseTargetResults()
	event.Output = ""
}
