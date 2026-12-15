import { z } from 'zod/v4';

export const TunableSchema = z.object({
	name: z.string(),
	value: z.string(),
	type: z.string(),
	writable: z.boolean()
});

export const TunablesPageSchema = z.object({
	last_page: z.number(),
	total: z.number().optional(),
	data: z.array(TunableSchema)
});

export type Tunable = z.infer<typeof TunableSchema>;
