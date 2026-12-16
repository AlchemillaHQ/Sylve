import { getSimpleContainers } from '$lib/api/container/container';
import { backupSeeds } from '$lib/components/zen/Datacenter/Backups/shared';
import { ui } from '$lib/stores/interface.svelte';
import type { BackupGuestScope } from '$lib/types/cluster/backups';
import { loadBackupJobsPageData } from '$lib/utils/backup-jobs-page';
import { parsePositiveSafeInteger } from '$lib/utils/backup-jobs-page-state';
import { error } from '@sveltejs/kit';

export async function load({ params }) {
	const ocId = parsePositiveSafeInteger(params.ocid);
	if (ocId === null) {
		error(404, 'Invalid container ID');
	}

	if (ui.zen) return { zen: true as const, cached: await backupSeeds() };

	const containers = await getSimpleContainers(params.node).catch(() => []);
	const own = containers.find((entry) => entry.ocId === ocId);
	const guestScope: BackupGuestScope = {
		kind: 'container',
		id: ocId,
		hostname: params.node,
		members: own?.stack
			? containers.filter((entry) => entry.stack === own.stack).map((entry) => entry.ocId)
			: [ocId]
	};
	const data = await loadBackupJobsPageData(guestScope);

	return {
		zen: false as const,
		...data,
		guestScope
	};
}
