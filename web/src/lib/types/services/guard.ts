import { z } from 'zod/v4';

export const GUARD_PROTECTIONS = ['sylve', 'ssh'] as const;
export const GuardProtectionNameSchema = z.enum(GUARD_PROTECTIONS);
export type GuardProtectionName = z.infer<typeof GuardProtectionNameSchema>;

export const GuardScopeSchema = z.enum(['ports', 'all']);
export type GuardScope = z.infer<typeof GuardScopeSchema>;

export const GuardSettingsSchema = z.object({
	id: z.number(),
	neverBan: z
		.array(z.string())
		.nullish()
		.transform((value) => value ?? []),
	ipv6Prefix: z.number().default(64),
	running: z.boolean().default(false),
	error: z.string().default(''),
	broadTrustedProxies: z
		.array(z.string())
		.nullish()
		.transform((value) => value ?? [])
});

export type GuardSettings = z.infer<typeof GuardSettingsSchema>;
export type GuardSettingsRequest = Pick<GuardSettings, 'neverBan' | 'ipv6Prefix'>;

export const GuardProtectionSchema = z.object({
	name: GuardProtectionNameSchema,
	enabled: z.boolean(),
	maxFailures: z.number(),
	findTime: z.number(),
	banTime: z.number(),
	escalate: z.boolean(),
	maxBanTime: z.number(),
	scope: GuardScopeSchema,
	ports: z
		.array(z.number())
		.nullish()
		.transform((value) => value ?? []),
	activeBans: z.number().default(0),
	lastFailureAt: z.string().nullish(),
	problem: z.string().default('')
});

export type GuardProtection = z.infer<typeof GuardProtectionSchema>;
export type GuardProtectionRequest = Pick<
	GuardProtection,
	'enabled' | 'maxFailures' | 'findTime' | 'banTime' | 'escalate' | 'maxBanTime' | 'scope'
>;

export const GuardBanSchema = z.object({
	id: z.number(),
	protection: z.string(),
	address: z.string(),
	reason: z.string().default(''),
	failures: z.number().default(0),
	offences: z.number().default(1),
	manual: z.boolean().default(false),
	bannedAt: z.string(),
	expiresAt: z
		.string()
		.nullish()
		.transform((value) => value ?? null),
	createdAt: z.string(),
	updatedAt: z.string()
});

export type GuardBan = z.infer<typeof GuardBanSchema>;

export type GuardBanRequest = {
	protection: GuardProtectionName;
	address: string;
	duration: number;
};
