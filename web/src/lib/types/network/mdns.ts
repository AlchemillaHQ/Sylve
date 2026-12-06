import { z } from 'zod/v4';

export const MdnsSettingsSchema = z.object({
	id: z.number(),
	interfaces: z.string().default(''),
	hostname: z.string().default(''),
	systemHostname: z.string().default(''),
	advertisedHostname: z.string().default(''),
	running: z.boolean().default(false),
	error: z.string().default(''),
	missingInterfaces: z.array(z.string()).default([])
});

export type MdnsSettings = z.infer<typeof MdnsSettingsSchema>;
export type MdnsSettingsRequest = Pick<MdnsSettings, 'interfaces' | 'hostname'>;

export const MdnsRecordSchema = z.object({
	id: z.number(),
	name: z.string(),
	type: z.string(),
	port: z.number(),
	txt: z
		.record(z.string(), z.string().nullable())
		.nullish()
		.transform((value) => value ?? {}),
	interfaces: z.string().default(''),
	createdAt: z.string(),
	updatedAt: z.string()
});

export type MdnsRecord = z.infer<typeof MdnsRecordSchema>;

export const MdnsRecordWithManagedSchema = MdnsRecordSchema.extend({
	managed: z.boolean(),
	source: z.string(),
	active: z.boolean().default(false),
	advertisedName: z.string().default(''),
	missingInterfaces: z.array(z.string()).default([]),
	problem: z.string().default('')
});

export type MdnsRecordWithManaged = z.infer<typeof MdnsRecordWithManagedSchema>;
