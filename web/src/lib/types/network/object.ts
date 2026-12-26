import { z } from 'zod/v4';
import type { Row } from '../components/tree-table';

export const NetworkObjectType = z.enum([
	'Host',
	'Network',
	'Port',
	'Country',
	'List',
	'Mac',
	'DUID',
	'FQDN'
]);

export type NetworkObjectKind = z.infer<typeof NetworkObjectType>;

export const ListsType = z.enum(['firehol', 'cloudflare', 'abusedb', 'netapi']);
export type ListsType = z.infer<typeof ListsType>;

export const NetworkObjectUsageSchema = z.object({
	type: z.enum(['vm', 'jail', 'switch', 'dhcp', 'firewall-traffic', 'firewall-nat', 'route']),
	id: z.number().int().positive(),
	name: z.string()
});

export type NetworkObjectUsage = z.infer<typeof NetworkObjectUsageSchema>;

export const NetworkObjectSchema = z.object({
	id: z.number().int().positive(),
	name: z.string(),
	type: NetworkObjectType,
	description: z.string().optional().default(''),
	autoUpdate: z.boolean().optional().default(true),
	refreshIntervalSeconds: z.number().int().optional().default(300),
	sourceChecksum: z.string().optional().default(''),
	resolutionChecksum: z.string().optional().default(''),
	lastRefreshAt: z.string().nullable().optional().default(null),
	lastRefreshError: z.string().optional().default(''),
	createdAt: z.string(),
	updatedAt: z.string(),
	isUsed: z.boolean().optional().default(false),
	isUsedBy: z.string().optional().default(''),
	usedBy: z
		.array(NetworkObjectUsageSchema)
		.nullish()
		.transform((value) => value ?? []),
	resolvedCount: z.number().int().nonnegative().optional(),
	entries: z
		.array(
			z.object({
				id: z.number().int().positive(),
				objectId: z.number().int().positive(),
				value: z.string(),
				createdAt: z.string(),
				updatedAt: z.string()
			})
		)
		.nullable(),
	resolutions: z
		.array(
			z.object({
				id: z.number().int().positive(),
				objectId: z.number().int().positive(),
				resolvedIp: z.string(),
				resolvedValue: z.string().optional().default(''),
				createdAt: z.string(),
				updatedAt: z.string()
			})
		)
		.nullable()
});

export type NetworkObjectRow = Pick<
	NetworkObject,
	'id' | 'name' | 'type' | 'entries' | 'updatedAt'
> &
	Row & {
		usedBy: string;
		usageLabels: string[];
		usages: NetworkObjectUsage[];
		refreshStatus: {
			type: NetworkObject['type'];
			at: string | null;
			err: string;
		};
	};

export type NetworkObject = z.infer<typeof NetworkObjectSchema>;

export const NetworkObjectResolvedSchema = z.object({
	values: z.array(z.string()),
	total: z.number().int().nonnegative()
});

export type NetworkObjectResolved = z.infer<typeof NetworkObjectResolvedSchema>;

export type NetworkObjectInput = { name: string; type: NetworkObjectKind; values: string[] };
