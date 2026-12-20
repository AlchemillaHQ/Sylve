import { z } from 'zod/v4';

export const FileNodeSchema = z.object({
	id: z.string(),
	date: z.string().transform((s) => new Date(s)),
	type: z.string(),
	lazy: z.boolean().optional(),
	size: z.number().min(0).optional(),
	mode: z.string().optional(),
	owner: z.string().optional(),
	group: z.string().optional(),
	link: z.string().optional(),
	broken: z.boolean().optional(),
	special: z.string().optional(),
	mount: z.string().optional(),
	protected: z.string().optional()
});

export type FileNode = z.infer<typeof FileNodeSchema>;

export const FilePropertiesSchema = FileNodeSchema.extend({
	uid: z.number(),
	gid: z.number(),
	allocated: z.number().optional(),
	created: z
		.string()
		.transform((s) => new Date(s))
		.optional(),
	accessed: z.string().transform((s) => new Date(s)),
	permissionsProtected: z.string().optional(),
	recursiveProtected: z.string().optional()
});

export type FileProperties = z.infer<typeof FilePropertiesSchema>;

export const FileUsageSchema = z.object({
	files: z.number(),
	folders: z.number(),
	bytes: z.number(),
	allocated: z.number(),
	mounts: z.number(),
	unreadable: z.number()
});

export type FileUsage = z.infer<typeof FileUsageSchema>;

export const FileAccountSchema = z.object({
	name: z.string(),
	id: z.number()
});

export type FileAccount = z.infer<typeof FileAccountSchema>;

export const FileAccountsSchema = z.object({
	users: FileAccountSchema.array(),
	groups: FileAccountSchema.array()
});

export type FileAccounts = z.infer<typeof FileAccountsSchema>;

export const FilePermissionsResultSchema = z.object({
	updated: z.number(),
	failed: z.number(),
	mounts: z.number()
});

export type FilePermissionsResult = z.infer<typeof FilePermissionsResultSchema>;

export interface FilePermissionsChange {
	owner?: string;
	group?: string;
	mode?: string;
	recursive?: boolean;
}

export const FileListingSchema = z.object({
	entries: FileNodeSchema.array(),
	total: z.number(),
	matched: z.number(),
	truncated: z.boolean()
});

export type FileListing = z.infer<typeof FileListingSchema>;

export const DownloadTicketSchema = z.object({
	ticket: z.string(),
	expiresAt: z.string()
});

export type DownloadTicket = z.infer<typeof DownloadTicketSchema>;
