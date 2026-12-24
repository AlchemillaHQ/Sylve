import {
	BackupEventPageSchema,
	BackupEventProgressSchema,
	BackupJobSchema,
	BackupTargetDatasetInfoSchema,
	BackupTargetSchema,
	SnapshotPageSchema,
	type BackupEventPage,
	type BackupEventProgress,
	type BackupGuestFilter,
	type BackupJob,
	type BackupTargetDatasetInfo,
	type BackupTarget,
	type SnapshotPage
} from '$lib/types/cluster/backups';
import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import { parseGuestFromDatasetPath } from '$lib/utils/backup-jobs-page-state';
import {
	apiRequest,
	apiRequestData,
	apiRequestResult,
	getAPIErrorText,
	isAPIResponse
} from '$lib/utils/http';
import { z } from 'zod/v4';

export type BackupTargetInput = {
	name: string;
	sshHost: string;
	sshPort: number;
	sshKey?: string;
	backupRoot: string;
	createBackupRoot: boolean;
	description?: string;
	enabled: boolean;
};

export type BackupJobInput = {
	name: string;
	targetId: number;
	runnerNodeId: string;
	mode: 'dataset' | 'jail' | 'vm' | 'container';
	sourceDataset?: string;
	jailRootDataset?: string;
	pruneKeepLast: number;
	pruneKeepGenerations: number;
	pruneTarget: boolean;
	stopBeforeBackup: boolean;
	includeImages?: boolean;
	recursive: boolean;
	encrypted?: boolean;
	cronExpr: string;
	enabled: boolean;
};

export type RestoreFromTargetInput = {
	remoteDataset: string;
	snapshot: string;
	destinationDataset: string;
	restoreNodeId?: string;
	restoreNetwork?: boolean;
	operationId?: string;
	encryptionKey?: string;
	encryptionKeyFormat?: 'passphrase';
	rememberEncryptionKey?: boolean;
	containerCopy?: boolean;
	containerStack?: string;
	containerSubnet?: string;
};

export type BackupJobSnapshotsResult = {
	page: SnapshotPage;
	error: string;
};

const emptySnapshotPage = (): SnapshotPage => ({ items: [], nextCursor: '', hasMore: false });

export async function listBackupTargetsResult(): Promise<BackupTarget[] | APIResponse> {
	return await apiRequestResult('/cluster/backups/targets', z.array(BackupTargetSchema), 'GET');
}

export async function createBackupTarget(input: BackupTargetInput): Promise<APIResponse> {
	return await apiRequestResult('/cluster/backups/targets', APIResponseSchema, 'POST', input);
}

export async function updateBackupTarget(
	id: number,
	input: BackupTargetInput
): Promise<APIResponse> {
	return await apiRequestResult(`/cluster/backups/targets/${id}`, APIResponseSchema, 'PUT', input);
}

export async function deleteBackupTarget(id: number): Promise<APIResponse> {
	return await apiRequestResult(`/cluster/backups/targets/${id}`, APIResponseSchema, 'DELETE');
}

export async function validateBackupTarget(id: number, nodeId: string): Promise<APIResponse> {
	const params = new URLSearchParams();
	if (nodeId.trim() !== '') {
		params.set('nodeId', nodeId.trim());
	}
	const query = params.toString();
	return await apiRequestResult(
		`/cluster/backups/targets/${id}/validate${query ? `?${query}` : ''}`,
		APIResponseSchema,
		'POST',
		{}
	);
}

export async function resetBackupTargetHostKey(
	id: number,
	expectedRevision: number
): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/backups/targets/${id}/host-key/reset`,
		APIResponseSchema,
		'POST',
		{ expectedRevision, confirmed: true }
	);
}

export async function listBackupJobsResult(
	targetId?: number,
	guest?: BackupGuestFilter
): Promise<BackupJob[] | APIResponse> {
	if (guest?.kind === 'container' && (guest.members?.length ?? 0) > 1) {
		const jobs = await listBackupJobsResult(targetId);
		if (isAPIResponse(jobs)) return jobs;
		return jobs.filter(
			(job) =>
				job.mode === 'container' &&
				guest.members?.includes(parseGuestFromDatasetPath(job.sourceDataset).id)
		);
	}
	const params = new URLSearchParams();
	if (targetId && targetId > 0) {
		params.set('targetId', String(targetId));
	}
	if (guest && guest.id > 0) {
		params.set('guestType', guest.kind);
		params.set('guestId', String(guest.id));
	}
	const query = params.toString();
	return await apiRequestResult(
		`/cluster/backups/jobs${query ? `?${query}` : ''}`,
		z.array(BackupJobSchema),
		'GET'
	);
}

export async function getTargetRunningJobIds(targetId: number): Promise<number[]> {
	return await apiRequestData(
		`/cluster/backups/targets/${targetId}/running-jobs`,
		z.array(z.number()),
		'GET'
	);
}

export async function createBackupJob(input: BackupJobInput): Promise<APIResponse> {
	return await apiRequestResult('/cluster/backups/jobs', APIResponseSchema, 'POST', input);
}

export async function updateBackupJob(id: number, input: BackupJobInput): Promise<APIResponse> {
	return await apiRequestResult(`/cluster/backups/jobs/${id}`, APIResponseSchema, 'PUT', input);
}

export async function deleteBackupJob(id: number): Promise<APIResponse> {
	return await apiRequestResult(`/cluster/backups/jobs/${id}`, APIResponseSchema, 'DELETE');
}

export async function runBackupJob(id: number): Promise<APIResponse> {
	return await apiRequestResult(`/cluster/backups/jobs/${id}/run`, APIResponseSchema, 'POST', {});
}

export async function getBackupEventProgress(
	id: number,
	nodeId?: string
): Promise<BackupEventProgress> {
	const params = new URLSearchParams();
	if (nodeId && nodeId.trim() !== '') {
		params.set('nodeId', nodeId.trim());
	}
	const query = params.toString();
	return await apiRequestData(
		`/cluster/backups/events/${id}/progress${query ? `?${query}` : ''}`,
		BackupEventProgressSchema,
		'GET'
	);
}

export type BackupEventPageQuery = {
	nodeId: string;
	page: number;
	size: number;
	sortField: string;
	sortDir: 'asc' | 'desc';
	jobId?: number;
	statuses?: string[];
	search?: string;
};

export async function listBackupEventsPage(
	query: BackupEventPageQuery,
	signal?: AbortSignal
): Promise<BackupEventPage | APIResponse> {
	const params = new URLSearchParams();
	if (query.nodeId) params.set('nodeId', query.nodeId);
	params.set('page', String(query.page));
	params.set('size', String(query.size));
	params.set('sort[0][field]', query.sortField);
	params.set('sort[0][dir]', query.sortDir);
	if (query.jobId) params.set('jobId', String(query.jobId));
	if (query.statuses?.length) params.set('status', query.statuses.join(','));
	if (query.search?.trim()) params.set('search', query.search.trim());
	return await apiRequestResult(
		`/cluster/backups/events/remote?${params.toString()}`,
		BackupEventPageSchema,
		'GET',
		undefined,
		{ signal }
	);
}

export async function listBackupJobSnapshots(
	jobId: number,
	cursor = '',
	limit = 100
): Promise<BackupJobSnapshotsResult> {
	const params = new URLSearchParams();
	params.set('limit', String(limit));
	if (cursor.trim() !== '') params.set('cursor', cursor.trim());
	const response = await apiRequest(
		`/cluster/backups/jobs/${jobId}/snapshots?${params.toString()}`,
		SnapshotPageSchema,
		'GET',
		undefined,
		{ raw: true }
	);

	if (!isAPIResponse(response)) {
		return { page: emptySnapshotPage(), error: 'Failed to load snapshots from the backup target' };
	}

	if (response.status === 'error') {
		return {
			page: emptySnapshotPage(),
			error: getAPIErrorText(response, 'Failed to load snapshots')
		};
	}

	const page = SnapshotPageSchema.safeParse(response.data);
	if (!page.success) {
		return { page: emptySnapshotPage(), error: 'Invalid snapshot response from the backup target' };
	}

	return { page: page.data, error: '' };
}

export async function restoreBackupJob(
	jobId: number,
	snapshot: string,
	encryptionKey = '',
	rememberEncryptionKey = false
): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/backups/jobs/${jobId}/restore`,
		APIResponseSchema,
		'POST',
		{
			snapshot,
			encryptionKey,
			encryptionKeyFormat: 'passphrase',
			rememberEncryptionKey
		}
	);
}

export async function listBackupTargetDatasets(
	targetId: number
): Promise<BackupTargetDatasetInfo[]> {
	return await apiRequestData(
		`/cluster/backups/targets/${targetId}/datasets`,
		z.array(BackupTargetDatasetInfoSchema),
		'GET'
	);
}

export async function listBackupTargetDatasetSnapshots(
	targetId: number,
	dataset: string,
	cursor = '',
	limit = 100
): Promise<SnapshotPage> {
	const params = new URLSearchParams();
	params.set('dataset', dataset);
	params.set('limit', String(limit));
	if (cursor.trim() !== '') params.set('cursor', cursor.trim());
	return await apiRequestData(
		`/cluster/backups/targets/${targetId}/datasets/snapshots?${params.toString()}`,
		SnapshotPageSchema,
		'GET'
	);
}

export async function restoreBackupFromTarget(
	targetId: number,
	input: RestoreFromTargetInput
): Promise<APIResponse> {
	return await apiRequestResult(
		`/cluster/backups/targets/${targetId}/restore`,
		APIResponseSchema,
		'POST',
		input
	);
}
