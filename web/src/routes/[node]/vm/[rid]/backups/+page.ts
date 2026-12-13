import { backupSeeds } from '$lib/components/zen/Datacenter/Backups/shared';
import { ui } from '$lib/stores/interface.svelte';
import type { BackupGuestScope } from '$lib/types/cluster/backups';
import { loadBackupJobsPageData } from '$lib/utils/backup-jobs-page';
import { parsePositiveSafeInteger } from '$lib/utils/backup-jobs-page-state';
import { error } from '@sveltejs/kit';

export async function load({ params }) {
	const rid = parsePositiveSafeInteger(params.rid);
	if (rid === null) {
		error(404, 'Invalid VM ID');
	}

	if (ui.zen) return { zen: true as const, cached: await backupSeeds() };

	const guestScope: BackupGuestScope = {
		kind: 'vm',
		id: rid,
		hostname: params.node
	};
	const data = await loadBackupJobsPageData(guestScope);

	return {
		zen: false as const,
		...data,
		guestScope
	};
}
