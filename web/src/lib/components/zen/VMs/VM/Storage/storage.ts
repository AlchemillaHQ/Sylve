/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { APIResponse } from '$lib/types/common';
import type { VM, VMStorage, VMStorageEmulationType } from '$lib/types/vm/vm';
import type { Dataset } from '$lib/types/zfs/dataset';
import type { DownloadImageOption } from '$lib/utils/utilities/downloader';
import { requestError, vmCode } from '../../vms';

export type Kind = 'empty' | 'image' | 'media' | 'folder' | 'import';
export type Field =
	| 'name'
	| 'pool'
	| 'size'
	| 'emulation'
	| 'bootOrder'
	| 'image'
	| 'dataset'
	| 'target'
	| 'rawPath';

export type Problem = { field?: Field; message: string };
export type Choice = { value: string; label: string; detail?: string; reason?: string };
export type PoolChoice = { name: string; free: number | null; blocked: string };

export const TYPES: Record<VMStorage['type'], { label: string; icon: string }> = {
	zvol: { label: 'ZFS Volume', icon: 'icon-[lucide--hard-drive]' },
	raw: { label: 'RAW File', icon: 'icon-[lucide--file-box]' },
	image: { label: 'Image', icon: 'icon-[lucide--disc-3]' },
	filesystem: { label: 'Shared Folder', icon: 'icon-[lucide--folder-symlink]' }
};

export const EMULATIONS: Record<VMStorageEmulationType, string> = {
	nvme: 'NVMe',
	'virtio-blk': 'VirtIO Block',
	'ahci-hd': 'AHCI Disk',
	'ahci-cd': 'AHCI CD-ROM',
	'virtio-9p': 'VirtIO 9P'
};

export const DISK_EMULATIONS: VMStorageEmulationType[] = ['nvme', 'virtio-blk', 'ahci-hd'];
export const MEDIA_EMULATIONS: VMStorageEmulationType[] = [
	'ahci-cd',
	'nvme',
	'virtio-blk',
	'ahci-hd'
];

export type Writable = Exclude<VMStorageEmulationType, 'virtio-9p' | 'ahci-cd'>;
export type Readable = Exclude<VMStorageEmulationType, 'virtio-9p'>;

export const KINDS: Record<
	Kind,
	{ label: string; title: string; icon: string; action: string; saving: string }
> = {
	empty: {
		label: 'Empty Disk',
		title: 'Add Empty Disk',
		icon: 'icon-[lucide--hard-drive]',
		action: 'Add Disk',
		saving: 'Creating…'
	},
	image: {
		label: 'Disk From Image',
		title: 'Add Disk From Image',
		icon: 'icon-[lucide--copy-plus]',
		action: 'Add Disk',
		saving: 'Copying the Image…'
	},
	media: {
		label: 'Installation Media',
		title: 'Attach Installation Media',
		icon: 'icon-[lucide--disc-3]',
		action: 'Attach Media',
		saving: 'Attaching…'
	},
	folder: {
		label: 'Shared Folder',
		title: 'Share a Folder',
		icon: 'icon-[lucide--folder-symlink]',
		action: 'Share Folder',
		saving: 'Sharing…'
	},
	import: {
		label: 'Import Existing',
		title: 'Import Existing Storage',
		icon: 'icon-[lucide--hard-drive-upload]',
		action: 'Import',
		saving: 'Importing…'
	}
};

export const TARGET = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;

export function isDisk(storage: VMStorage): boolean {
	return storage.type === 'zvol' || storage.type === 'raw';
}

export function usedBootOrders(vm: VM, except?: number): number[] {
	return vm.storages
		.filter((storage) => storage.type !== 'filesystem' && storage.id !== except)
		.map((storage) => storage.bootOrder)
		.filter((order): order is number => typeof order === 'number');
}

export function nextBootOrder(vm: VM): number {
	const used = new Set(usedBootOrders(vm));
	let order = 0;
	while (used.has(order)) order += 1;
	return order;
}

export function sourceOf(storage: VMStorage, images: DownloadImageOption[] | null): string {
	if (storage.type === 'image') {
		if (!images) return 'Loading…';
		return images.find((image) => image.value === storage.uuid)?.label ?? 'Download Missing';
	}
	return storage.dataset?.name || storage.pool || '—';
}

export function attachedDatasets(vms: VM[]): Map<string, string> {
	const used = new Map<string, string>();
	for (const vm of vms) {
		for (const storage of vm.storages) {
			if (storage.dataset?.guid) used.set(storage.dataset.guid, vm.name);
		}
	}
	return used;
}

export function datasetLabel(dataset: Dataset): string {
	return dataset.name;
}

const PROBLEMS: Record<string, Problem> = {
	invalid_storage_name: { field: 'name', message: 'Use 1–128 characters' },
	invalid_pool: { field: 'pool', message: 'Pick a pool' },
	pool_not_found: { field: 'pool', message: 'It isn’t on this node' },
	invalid_size: { field: 'size', message: 'Use a size like 16 GiB' },
	target_size_too_small: { field: 'size', message: 'It’s smaller than the image' },
	insufficient_space_in_pool: { field: 'size', message: 'It’s more than the pool has free' },
	shrinking_storage_not_supported: { field: 'size', message: 'Disks can only grow' },
	new_size_must_be_greater_than_or_equal_to_current_volsize: {
		field: 'size',
		message: 'Disks can only grow'
	},
	invalid_boot_order: { field: 'bootOrder', message: 'Use 0 or more' },
	boot_order_index_already_in_use: { field: 'bootOrder', message: 'Already in use' },
	invalid_storage_emulation: { field: 'emulation', message: 'Not supported' },
	download_uuid_required: { field: 'image', message: 'Pick an image' },
	download_not_found: { field: 'image', message: 'It’s no longer downloaded' },
	download_not_ready: { field: 'image', message: 'It hasn’t finished downloading' },
	source_file_missing: { field: 'image', message: 'Its file is missing' },
	unsupported_disk_image_format: { field: 'image', message: 'This image format isn’t supported' },
	unsafe_disk_image_backing_chain: {
		field: 'image',
		message: 'It depends on other image files, so it can’t be copied'
	},
	optical_media_requires_read_only_attachment: {
		field: 'image',
		message: 'Attach ISO images as Installation Media'
	},
	invalid_source_virtual_size: { field: 'image', message: 'Its size couldn’t be read' },
	filesystem_dataset_guid_required: { field: 'dataset', message: 'Pick a file system' },
	filesystem_dataset_not_found: { field: 'dataset', message: 'It no longer exists' },
	filesystem_dataset_mountpoint_not_usable: {
		field: 'dataset',
		message: 'It isn’t mounted where the VM can use it'
	},
	zvol_dataset_guid_required: { field: 'dataset', message: 'Pick a volume' },
	zvol_dataset_not_found: { field: 'dataset', message: 'It no longer exists' },
	zvol_dataset_not_found_in_pool: { field: 'dataset', message: 'It isn’t on the chosen pool' },
	zvol_dataset_already_attached: { field: 'dataset', message: 'Another VM uses this volume' },
	invalid_filesystem_target_name: {
		field: 'target',
		message: 'Letters, digits, . _ - only'
	},
	filesystem_target_already_in_use: { field: 'target', message: 'Another folder uses this tag' },
	invalid_raw_path: { field: 'rawPath', message: 'Use an absolute path' },
	raw_path_does_not_exist: { field: 'rawPath', message: 'Nothing exists at this path' },
	raw_path_must_be_regular_file: { field: 'rawPath', message: 'It isn’t a regular file' },
	storage_dataset_already_exists: {
		message: 'Sylve found leftover storage with the same ID. Remove it and try again.'
	},
	no_free_indices_available: { message: 'No more devices fit on this VM.' },
	no_free_indices_available_for_cloud_init_iso: { message: 'No more devices fit on this VM.' },
	replication_run_in_progress: { message: 'A replication run is in progress. Try again later.' },
	backing_deletion_not_supported: { message: 'Only disks can have their data deleted.' },
	unsafe_managed_storage_backing: {
		message: 'Sylve couldn’t confirm which data belongs to this disk, so nothing was deleted.'
	},
	size_edit_not_supported_for_disk_image_storage: {
		field: 'size',
		message: 'Images can’t be resized'
	},
	size_edit_not_supported_for_filesystem_storage: {
		field: 'size',
		message: 'Shared folders have no size'
	}
};

export function storageProblem(response: APIResponse, fallback: string): Problem {
	return PROBLEMS[vmCode(response)] ?? { message: requestError(response, fallback) };
}
