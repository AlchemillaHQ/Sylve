/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { z } from 'zod/v4';
import type { Row } from '../components/tree-table';

export const FlagsSchema = z.object({
	raw: z.number(),
	desc: z.array(z.string()).nullable().default([])
});

export const IPv4Schema = z.object({
	ip: z.string(),
	netmask: z.string(),
	broadcast: z.string()
});

export const IPv6Schema = z.object({
	ip: z.string(),
	prefixLength: z.number(),
	scopeId: z.number(),
	autoConf: z.boolean(),
	tentative: z.boolean().default(false),
	duplicated: z.boolean().default(false),
	detached: z.boolean(),
	deprecated: z.boolean(),
	lifeTimes: z.object({
		preferred: z.number(),
		valid: z.number()
	})
});

export const MediaSchema = z.object({
	type: z.string(),
	subtype: z.string(),
	speedMbps: z.number().default(0),
	options: z.array(z.string()).nullable().default([]),
	mode: z.string(),
	rawCurrent: z.number(),
	rawActive: z.number(),
	status: z.string()
});

export const ND6Schema = FlagsSchema;

export const STPSchema = z.object({
	priority: z.number(),
	hellotime: z.number(),
	fwddelay: z.number(),
	maxage: z.number(),
	holdcnt: z.number(),
	proto: z.string(),
	rootId: z.string(),
	rootPriority: z.number(),
	ifcost: z.number(),
	port: z.number()
});

export const BridgeMemberSchema = z.object({
	name: z.string(),
	flags: FlagsSchema,
	ifmaxaddr: z.number(),
	state: z.number(),
	priority: z.number(),
	port: z.number(),
	pathCost: z.number()
});

export const IfaceSchema = z.object({
	name: z.string(),
	ether: z.string(),
	hwaddr: z.string().default(''),
	flags: FlagsSchema,
	mtu: z.number().nullable().optional(),
	metric: z.number().nullable().optional(),
	capabilities: z.object({
		enabled: FlagsSchema,
		supported: FlagsSchema
	}),
	driver: z.string().default(''),
	model: z.string().default(''),
	description: z.string().default(''),
	bridgeId: z.string().default(''),
	stp: STPSchema.nullable(),
	maxaddr: z.number(),
	timeout: z.number(),
	ipv4: z.array(IPv4Schema).default([]).nullable().optional(),
	ipv6: z.array(IPv6Schema).default([]).nullable().optional(),
	media: MediaSchema.nullable().optional(),
	nd6: ND6Schema.nullable().optional(),
	groups: z.array(z.string()).default([]).nullable().optional(),
	vlanParent: z.string().default('').optional(),
	vlanTag: z.number().int().default(0).optional(),
	bridgeMembers: z.array(BridgeMemberSchema).default([]).nullable().optional()
});

export type Iface = z.infer<typeof IfaceSchema>;

export type IfaceRow = Omit<Iface, 'ipv4' | 'ipv6'> &
	Row & {
		ipv4: string;
		ipv6: string;
		isBridge: boolean;
		isEpair: boolean;
		isTap: boolean;
	};
