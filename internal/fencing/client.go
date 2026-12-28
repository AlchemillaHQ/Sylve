// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package fencing

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"
)

const clientTimeout = 3 * time.Second

type Client struct {
	SocketPath string
}

func (c Client) Do(ctx context.Context, request Request) (Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, clientTimeout)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", c.SocketPath)
	if err != nil {
		return Response{}, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if err := json.NewEncoder(conn).Encode(request); err != nil {
		return Response{}, err
	}
	reader := bufio.NewScanner(conn)
	reader.Buffer(make([]byte, 0, 4096), 64*1024)
	if !reader.Scan() {
		if err := reader.Err(); err != nil {
			return Response{}, err
		}
		return Response{}, errors.New("fence_helper_no_response")
	}
	var response Response
	if err := json.Unmarshal(reader.Bytes(), &response); err != nil {
		return Response{}, err
	}
	if !response.OK {
		return response, errors.New(response.Error)
	}
	return response, nil
}
