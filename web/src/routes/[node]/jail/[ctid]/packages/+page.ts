import { getJailPackages } from '$lib/api/jail/packages';
import { ui } from '$lib/stores/interface.svelte';
import { isAPIResponse } from '$lib/utils/http';
import { error } from '@sveltejs/kit';

export async function load({ params, parent, url }) {
	const node = String(params.node);
	const ctId = Number(params.ctid);
	if (ui.zen) return { zen: true as const, node, ctId };
	const { jail } = await parent();
	if (!jail) error(404, 'Jail not found');
	if (jail.type !== 'freebsd') error(404, 'Packages are available only for FreeBSD jails');
	const result = await getJailPackages(ctId, { hostname: node });
	if (
		!isAPIResponse(result) &&
		((url.searchParams.has('jailId') && Number(url.searchParams.get('jailId')) !== result.jailId) ||
			(url.searchParams.has('guid') && url.searchParams.get('guid') !== result.guid))
	)
		error(404, 'Audit belongs to a different jail incarnation');
	return {
		zen: false as const,
		node,
		ctId,
		jail,
		packages: isAPIResponse(result) ? null : result,
		packagesError: isAPIResponse(result) ? result : null
	};
}
