import {
	getInitiators,
	getInitiatorsResult,
	getISCSIStatus,
	getISCSIStatusResult
} from '$lib/api/iscsi/initiator';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { ISCSIInitiatorSchema, ISCSIStatusSchema } from '$lib/types/iscsi/initiator';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch } from '$lib/utils/http';
import type { PageLoad } from './$types';

export const load = (async ({ params }) => {
	const node = params.node;
	if (ui.zen) {
		if (!(await canReadHost(node))) {
			return {
				zen: true as const,
				hostname: node,
				denied: true,
				initiators: [],
				fresh: false,
				status: null,
				statusFresh: false
			};
		}
		let fresh = false;
		let statusFresh = false;
		const [initiators, status] = await Promise.all([
			cachedFetch(
				'iscsi-initiators',
				() => {
					fresh = true;
					return getInitiatorsResult({ hostname: node });
				},
				SEVEN_DAYS,
				false,
				node,
				ISCSIInitiatorSchema.array()
			),
			cachedFetch(
				'iscsi-status',
				() => {
					statusFresh = true;
					return getISCSIStatusResult({ hostname: node });
				},
				SEVEN_DAYS,
				false,
				node,
				ISCSIStatusSchema
			)
		]);
		return {
			zen: true as const,
			hostname: node,
			denied: false,
			initiators,
			fresh,
			status,
			statusFresh
		};
	}

	const cacheDuration = SEVEN_DAYS;
	const [initiators, status] = await Promise.all([
		cachedFetch('iscsi-initiators', async () => await getInitiators(), cacheDuration),
		cachedFetch('iscsi-status', async () => await getISCSIStatus(), cacheDuration)
	]);

	return {
		zen: false as const,
		initiators,
		status
	};
}) satisfies PageLoad;
