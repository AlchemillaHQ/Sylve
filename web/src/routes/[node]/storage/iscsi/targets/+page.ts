import {
	getTargetSessions,
	getTargetSessionsResult,
	getTargets,
	getTargetsResult,
	TargetSessionsSchema
} from '$lib/api/iscsi/target';
import { getDatasets } from '$lib/api/zfs/datasets';
import { ui } from '$lib/stores/interface.svelte';
import { canReadHost } from '$lib/stores/permissions.svelte';
import { ISCSITargetSchema } from '$lib/types/iscsi/target';
import { GZFSDatasetTypeSchema } from '$lib/types/zfs/dataset';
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
				targets: [],
				fresh: false,
				sessions: null,
				sessionsFresh: false
			};
		}
		let fresh = false;
		let sessionsFresh = false;
		const [targets, sessions] = await Promise.all([
			cachedFetch(
				'iscsi-targets',
				() => {
					fresh = true;
					return getTargetsResult(node);
				},
				SEVEN_DAYS,
				false,
				node,
				ISCSITargetSchema.array()
			),
			cachedFetch(
				'iscsi-target-sessions',
				() => {
					sessionsFresh = true;
					return getTargetSessionsResult({ hostname: node });
				},
				SEVEN_DAYS,
				false,
				node,
				TargetSessionsSchema
			)
		]);
		return {
			zen: true as const,
			hostname: node,
			denied: false,
			targets,
			fresh,
			sessions,
			sessionsFresh
		};
	}

	const cacheDuration = SEVEN_DAYS;
	const [targets, volumes, sessions] = await Promise.all([
		cachedFetch('iscsi-targets', async () => await getTargets(), cacheDuration),
		cachedFetch(
			'zfs-volumes',
			async () => await getDatasets(GZFSDatasetTypeSchema.enum.VOLUME),
			cacheDuration
		),
		cachedFetch('iscsi-target-sessions', async () => await getTargetSessions(), cacheDuration)
	]);

	return {
		zen: false as const,
		node,
		targets,
		volumes,
		sessions
	};
}) satisfies PageLoad;
