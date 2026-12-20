import { storage } from '$lib';
import { getFiles } from '$lib/api/system/file-explorer';
import { ui } from '$lib/stores/interface.svelte';
import { isSuperuser, loadPermissions } from '$lib/stores/permissions.svelte';
import { cachedFetch, isAPIResponse } from '$lib/utils/http';
import { error } from '@sveltejs/kit';

export async function load({ params }) {
	if (ui.zen) {
		await loadPermissions();
		return {
			node: params.node,
			path: '/',
			files: [],
			filesError: null,
			denied: !isSuperuser()
		};
	}

	const list = (path: string) =>
		cachedFetch(
			`fx-files:${path}`,
			async () => await getFiles(path, params.node),
			1,
			false,
			params.node
		);

	let path = storage.fileExplorerCurrentPath || '/';
	let result = await list(path);
	if (isAPIResponse(result) && path !== '/') {
		path = '/';
		result = await list(path);
	}
	if (isAPIResponse(result)) {
		if (result.message === 'superuser_required') error(403, 'superuser_required');
		return {
			node: params.node,
			path,
			files: [],
			filesError: result,
			denied: false
		};
	}

	return {
		node: params.node,
		path,
		files: result,
		filesError: null,
		denied: false
	};
}
