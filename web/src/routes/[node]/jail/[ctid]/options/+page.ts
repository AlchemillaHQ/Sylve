import { getJailByCTID, getJailRootMountPoint } from '$lib/api/jail/jail';
import { getBasicInfoResult } from '$lib/api/info/basic';
import type { APIResponse } from '$lib/types/common';
import type { BasicInfo } from '$lib/types/info/basic';
import type { Jail } from '$lib/types/jail/jail';
import { SEVEN_DAYS } from '$lib/utils.js';
import { cachedFetch, isAPIResponse } from '$lib/utils/http';
import { error } from '@sveltejs/kit';
import { ui } from '$lib/stores/interface.svelte';

export async function load({ params }) {
	const cacheDuration = SEVEN_DAYS;
	const ctId = Number(params.ctid);
	const node = String(params.node);
	if (!Number.isSafeInteger(ctId) || ctId <= 0) {
		error(404, 'Invalid jail CTID');
	}
	if (ui.zen) return { zen: true as const, node, ctId };

	const [jailResult, basicInfoResult, jailRootResult] = await Promise.all([
		cachedFetch(
			`jail-${ctId}`,
			async () => getJailByCTID(ctId, { hostname: node }),
			cacheDuration,
			false,
			node
		),
		cachedFetch(
			'basic-info',
			async () => getBasicInfoResult({ hostname: node }),
			cacheDuration,
			false,
			node
		),
		getJailRootMountPoint(ctId, { hostname: node })
	]);
	const jailError = (isAPIResponse(jailResult) ? jailResult : null) as APIResponse | null;
	const jail = (isAPIResponse(jailResult) ? null : jailResult) as Jail | null;
	const basicInfoError = (
		isAPIResponse(basicInfoResult) ? basicInfoResult : null
	) as APIResponse | null;
	const basicInfo = (isAPIResponse(basicInfoResult) ? null : basicInfoResult) as BasicInfo | null;
	const jailRootError = (
		isAPIResponse(jailRootResult) ? jailRootResult : null
	) as APIResponse | null;

	return {
		zen: false as const,
		node,
		ctId,
		jail,
		jailError,
		devFSDisabled: basicInfo?.devFSDisabled ?? false,
		basicInfoError,
		jailRoot: isAPIResponse(jailRootResult) ? null : jailRootResult.mountPoint,
		jailRootError
	};
}
