import { getDownloadStorageChoices, getDownloadsResult } from '$lib/api/utilities/downloader';
import { ui } from '$lib/stores/interface.svelte';
import type { APIResponse } from '$lib/types/common';
import type { Download, DownloadStorageChoices } from '$lib/types/utilities/downloader';
import { SEVEN_DAYS } from '$lib/utils';
import { cachedFetch, getAPIErrorText, isAPIResponse } from '$lib/utils/http';

export async function load({ params }) {
	const node = params.node;
	if (ui.zen) {
		return {
			zen: true as const,
			node,
			downloads: [] as Download[],
			storageChoices: { choices: [] } as DownloadStorageChoices,
			loadErrors: [] as APIResponse[]
		};
	}
	const cacheDuration = SEVEN_DAYS;
	const [result, storageResult] = await Promise.all([
		cachedFetch(
			'download-list',
			async () => getDownloadsResult({ hostname: node }),
			cacheDuration,
			false,
			node
		),
		getDownloadStorageChoices({ hostname: node })
	]);

	return {
		zen: false as const,
		node,
		downloads: isAPIResponse(result) ? [] : result,
		storageChoices: isAPIResponse(storageResult)
			? {
					choices: [{ storagePool: '', label: 'Default', available: true }],
					error: getAPIErrorText(storageResult, 'request_failed')
				}
			: storageResult,
		loadErrors: isAPIResponse(result) ? [result] : []
	};
}
