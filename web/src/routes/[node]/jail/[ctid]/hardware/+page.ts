import { getCPUInfoResult } from '$lib/api/info/cpu.js';
import { getRAMInfoResult } from '$lib/api/info/ram';
import { getJailByCTID } from '$lib/api/jail/jail';
import { hostDetail } from '$lib/stores/permissions.svelte';
import type { APIResponse } from '$lib/types/common';
import type { Jail } from '$lib/types/jail/jail';
import { ALWAYS_REFRESH, SEVEN_DAYS } from '$lib/utils.js';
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

	const [jailResult, ramResult, cpuResult] = await Promise.all([
		cachedFetch(
			`jail-${ctId}`,
			async () => getJailByCTID(ctId, { hostname: node }),
			cacheDuration,
			false,
			node
		),
		hostDetail(
			node,
			() =>
				cachedFetch(
					'ram-info',
					async () => await getRAMInfoResult({ hostname: node }),
					ALWAYS_REFRESH,
					false,
					node
				),
			{ total: 0, free: 0, usedPercent: 0 }
		),
		hostDetail(
			node,
			() =>
				cachedFetch(
					'cpu-info',
					async () => await getCPUInfoResult({ hostname: node }),
					cacheDuration,
					false,
					node
				),
			null
		)
	]);
	const jailError = (isAPIResponse(jailResult) ? jailResult : null) as APIResponse | null;
	const jail = (isAPIResponse(jailResult) ? null : jailResult) as Jail | null;

	return {
		zen: false as const,
		node,
		ctId,
		jail,
		jailError,
		ram: isAPIResponse(ramResult) ? null : ramResult,
		ramError: (isAPIResponse(ramResult) ? ramResult : null) as APIResponse | null,
		cpu: isAPIResponse(cpuResult) ? null : cpuResult,
		cpuError: (isAPIResponse(cpuResult) ? cpuResult : null) as APIResponse | null
	};
}
