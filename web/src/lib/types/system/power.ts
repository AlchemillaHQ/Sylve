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

const list = <T extends z.ZodType>(item: T) =>
	z
		.array(item)
		.nullish()
		.transform((value) => value ?? []);

export const PowerGuestTypeSchema = z.enum(['vm', 'jail', 'container']);

export const PowerOperationSummarySchema = z.object({
	id: z.number().int(),
	uuid: z.string(),
	action: z.string(),
	source: z.string(),
	requestedBy: z.string().default(''),
	status: z.string(),
	phase: z.string().default(''),
	message: z.string().default(''),
	error: z.string().default(''),
	deadline: z.string().nullish(),
	startedAt: z.string().nullish(),
	finishedAt: z.string().nullish(),
	createdAt: z.string(),
	updatedAt: z.string(),
	maintenance: z.boolean().default(false),
	exitAfterBoot: z.boolean().default(false),
	reason: z.string().default('')
});

export const PowerHistoryPageSchema = z.object({
	last_page: z.number().int(),
	data: list(PowerOperationSummarySchema)
});

export const PowerOperationGuestSchema = z.object({
	id: z.number().int(),
	operationId: z.number().int(),
	guestType: PowerGuestTypeSchema,
	guestId: z.number().int(),
	name: z.string().default(''),
	step: z.number().int(),
	startOrder: z.number().int().default(0),
	plan: z.string(),
	policyId: z.number().int().nullish(),
	targetNodeId: z.string().default(''),
	wasRunning: z.boolean().default(false),
	startAtBoot: z.boolean().default(false),
	timeoutSeconds: z.number().int().default(0),
	status: z.string(),
	result: z.string().default(''),
	taskId: z.number().int().nullish(),
	error: z.string().default(''),
	startedAt: z.string().nullish(),
	finishedAt: z.string().nullish()
});

export const PowerMoveBackSchema = z.object({
	guestType: PowerGuestTypeSchema,
	guestId: z.number().int(),
	name: z.string().default(''),
	kind: z.enum(['failover', 'migrate']),
	policyId: z.number().int().nullish(),
	currentNodeId: z.string(),
	targetPools: z.record(z.string(), z.string()).catch({}).default({}),
	automatic: z.boolean().default(false)
});

export const PowerOperationSchema = PowerOperationSummarySchema.extend({
	guests: list(PowerOperationGuestSchema),
	moveBack: list(PowerMoveBackSchema)
});

export const PowerRCScriptStateSchema = z
	.enum(['current', 'missing', 'package', 'outdated', 'modified', 'unknown'])
	.catch('unknown');

export const PowerConsoleSchema = z.object({
	script: PowerRCScriptStateSchema
});

export const NodeMaintenanceSchema = z.object({
	nodeId: z.string(),
	state: z.enum(['entering', 'active']).catch('active'),
	reason: z.string().default(''),
	requestedBy: z.string().default(''),
	operationUuid: z.string().default(''),
	exitAfterBoot: z.boolean().default(false),
	bootId: z.string().default(''),
	requestedAt: z.string(),
	updatedAt: z.string()
});

export const PowerStatusSchema = z.object({
	supported: z.boolean(),
	clustered: z.boolean().default(false),
	reason: z.string().default(''),
	activeOperation: PowerOperationSchema.nullable(),
	console: PowerConsoleSchema,
	maintenance: NodeMaintenanceSchema.nullish()
});

export const PowerPlannedGuestSchema = z.object({
	guestType: PowerGuestTypeSchema,
	guestId: z.number().int(),
	name: z.string().default(''),
	startOrder: z.number().int().default(0),
	startAtBoot: z.boolean().default(false),
	step: z.number().int(),
	timeoutSeconds: z.number().int().default(0),
	plan: z.string().default('stop'),
	running: z.boolean().default(true),
	policyId: z.number().int().nullish(),
	targetNodeId: z.string().default(''),
	handoffTargets: list(z.string()),
	note: z.string().default('')
});

export const PowerBlockerSchema = z.object({
	kind: z.string(),
	message: z.string(),
	guestType: z.string().default(''),
	guestId: z.number().int().default(0)
});

export const PowerWarningSchema = z.object({
	kind: z.string(),
	message: z.string()
});

export const PowerPreflightSchema = z.object({
	action: z.string(),
	maintenance: z.boolean().default(false),
	clustered: z.boolean().default(false),
	supported: z.boolean(),
	reason: z.string().default(''),
	guests: list(PowerPlannedGuestSchema),
	targetNodes: list(z.object({ id: z.string(), hostname: z.string() })),
	estimatedSeconds: z.number().int().default(0),
	blockers: list(PowerBlockerSchema),
	warnings: list(PowerWarningSchema),
	shutdownPolicy: z.string().default(''),
	suggestHandoff: z.boolean().default(false)
});

export const PowerStartedGuestSchema = z.object({
	guestType: PowerGuestTypeSchema,
	guestId: z.number().int(),
	name: z.string().default(''),
	taskId: z.number().int().nullish(),
	error: z.string().default('')
});

export const PowerBlockedDataSchema = z.object({ blockers: list(PowerBlockerSchema) });

export type PowerAction = 'reboot' | 'poweroff' | 'maintenance';
export type PowerGuestPlan = 'stop' | 'handoff' | 'migrate';
export interface PowerGuestPlacement {
	guestType: PowerGuestType;
	guestId: number;
	plan: PowerGuestPlan;
	targetNodeId?: string;
	targetPools?: Record<string, string>;
}
export interface PowerStartRequest {
	action: PowerAction;
	maintenance?: boolean;
	exitAfterBoot?: boolean;
	reason?: string;
	guests?: PowerGuestPlacement[];
}
export type PowerDecision = 'retry' | 'skip' | 'abort';
export type PowerGuestType = z.infer<typeof PowerGuestTypeSchema>;
export type PowerOperationSummary = z.infer<typeof PowerOperationSummarySchema>;
export type PowerOperationGuest = z.infer<typeof PowerOperationGuestSchema>;
export type PowerOperation = z.infer<typeof PowerOperationSchema>;
export type PowerMoveBack = z.infer<typeof PowerMoveBackSchema>;
export type PowerStatus = z.infer<typeof PowerStatusSchema>;
export type NodeMaintenance = z.infer<typeof NodeMaintenanceSchema>;
export type PowerPlannedGuest = z.infer<typeof PowerPlannedGuestSchema>;
export type PowerBlocker = z.infer<typeof PowerBlockerSchema>;
export type PowerWarning = z.infer<typeof PowerWarningSchema>;
export type PowerPreflight = z.infer<typeof PowerPreflightSchema>;
export type PowerStartedGuest = z.infer<typeof PowerStartedGuestSchema>;
export type PowerRCScriptState = z.infer<typeof PowerRCScriptStateSchema>;
