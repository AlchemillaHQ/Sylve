import { backupSeeds } from '$lib/components/zen/Datacenter/Backups/shared';
import { ui } from '$lib/stores/interface.svelte';
import { loadBackupJobsPageData } from '$lib/utils/backup-jobs-page';

export async function load() {
	if (ui.zen) return { zen: true as const, cached: await backupSeeds() };
	return { zen: false as const, ...(await loadBackupJobsPageData()) };
}
