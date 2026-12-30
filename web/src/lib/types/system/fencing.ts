/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { z } from 'zod/v4';

const strings = z
	.array(z.string())
	.nullish()
	.transform((value) => value ?? []);

export const NodeFenceSchema = z.object({
	nodeId: z.string(),
	mode: z.string().default('none'),
	drivers: z.string().default(''),
	effectiveMs: z.number().default(0),
	state: z.string().default('unavailable'),
	reason: z.string().default(''),
	kernel: z.string().default(''),
	generation: z.number().default(0),
	updatedAt: z.string().default('')
});

export const NodeFreezeSchema = z.object({
	nodeId: z.string(),
	reason: z.string().default(''),
	guestsVerifiedStopped: z.boolean().default(false),
	requestedAt: z.string().default('')
});

export const FencingTestSchema = z.object({
	bootId: z.string().default(''),
	kernel: z.string().default(''),
	mode: z.string().default(''),
	drivers: strings,
	startedAt: z.string().default(''),
	result: z.string().default(''),
	checkedAt: z.string().default('')
});

export const FencingStatusSchema = z.object({
	enabled: z.boolean().default(false),
	available: z.boolean().default(false),
	mode: z.string().default('none'),
	drivers: strings,
	effectiveMs: z.number().default(0),
	reason: z.string().default(''),
	kernel: z.string().default(''),
	tested: z.boolean().default(false),
	unproven: z.boolean().default(false),
	armed: z.boolean().default(false),
	state: z.string().default('unavailable'),
	armedGuests: z.number().default(0),
	debuggerOnPanic: z.number().default(0),
	panicRebootWait: z.number().default(0),
	memlocked: z.boolean().default(false),
	helperPid: z.number().default(0),
	watchdogdRunning: z.boolean().default(false),
	lastError: z.string().default(''),
	lastTest: FencingTestSchema.nullish(),
	testPending: z.boolean().default(false),
	inMaintenance: z.boolean().default(false)
});

export type NodeFence = z.infer<typeof NodeFenceSchema>;
export type NodeFreeze = z.infer<typeof NodeFreezeSchema>;
export type FencingStatus = z.infer<typeof FencingStatusSchema>;
export type FencingTest = z.infer<typeof FencingTestSchema>;
