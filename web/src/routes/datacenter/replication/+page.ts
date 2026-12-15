import { redirect } from '@sveltejs/kit';
import type { PageLoad } from './$types';

export const load = (() => {
	redirect(307, '/datacenter/replication/policies');
}) satisfies PageLoad;
