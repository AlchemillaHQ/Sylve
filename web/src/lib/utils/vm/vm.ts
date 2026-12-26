import type { CreateData, VM, VMLifecycleAction, VMLifecycleBadgeStyle } from '$lib/types/vm/vm';
import type { APIResponse } from '$lib/types/common';
import { toast } from 'svelte-sonner';
import { isValidIPv4, isValidIPv6, isValidVMName } from '../string';
import type { Download } from '$lib/types/utilities/downloader';
import { getInstallMedia } from '$lib/utils/utilities/downloader';
import { type ClusterNode } from '$lib/types/cluster/cluster';
import { kvStorage } from '$lib/types/db';
import { removeCache } from '$lib/utils/http';

export function checkCSMWrapCPUs(bootRom: string, vcpus: number): boolean {
	if (bootRom !== 'uefi_csmwrap' || vcpus >= 2) return true;
	toast.warning('CSMWrap requires at least 2 vCPUs.', {
		duration: 3000,
		position: 'bottom-center'
	});
	return false;
}

export function handleCSMWrapCPUError(response: Pick<APIResponse, 'message' | 'error'>): boolean {
	const text = `${response.message} ${toVMCreateErrorText(response.error)}`;
	if (!text.includes('csmwrap_requires_two_vcpus')) return false;
	checkCSMWrapCPUs('uefi_csmwrap', 1);
	return true;
}

export function isValidCreateData(
	modal: CreateData,
	downloads: Download[],
	maxVCPUs: number
): boolean {
	const toastConfig: Record<string, unknown> = {
		duration: 3000,
		position: 'bottom-center'
	};

	if (!modal.node || modal.node.trim() === '') {
		toast.error('Select a node', toastConfig);
		return false;
	}

	if (!isValidVMName(modal.name)) {
		toast.error('Invalid name', toastConfig);
		return false;
	}

	if (modal.id < 1 || modal.id > 9999) {
		toast.error('Invalid ID', toastConfig);
		return false;
	}

	if (new TextEncoder().encode(modal.description).length > 1024) {
		toast.error('Description must be 1024 bytes or fewer', toastConfig);
		return false;
	}

	if (modal.storage.type === 'raw' || modal.storage.type === 'zvol') {
		if (!modal.storage.pool || modal.storage.pool.length < 1) {
			toast.error('No ZFS pool selected', toastConfig);
			return false;
		}

		if (!modal.storage.size || modal.storage.size < 1024 * 1024 * 128) {
			toast.error('Disk size must be >= 128 MiB', toastConfig);
			return false;
		}

		if (modal.storage.emulation === '') {
			toast.error('No emulation type selected', toastConfig);
			return false;
		}
	}

	if (modal.storage.iso === '') {
		toast.error(`Select 'none' if you don't want an installation media`, toastConfig);
		return false;
	}

	if (
		!modal.advanced.cloudInit.enabled &&
		modal.storage.iso.toLowerCase() !== 'none' &&
		!getInstallMedia(downloads, false).some(
			(media) => media.value === modal.storage.iso && !media.blocked
		)
	) {
		toast.error('Selected installation media cannot be used without Cloud-Init', toastConfig);
		return false;
	}

	if (modal.network.switch !== '' && modal.network.switch.toLowerCase() !== 'none') {
		if (modal.network.emulation === '') {
			toast.error('No network emulation type selected', toastConfig);
			return false;
		}
	}

	if (!Number.isSafeInteger(modal.hardware.sockets) || modal.hardware.sockets < 1) {
		toast.error('Sockets must be an integer >= 1', toastConfig);
		return false;
	}

	if (!Number.isSafeInteger(modal.hardware.cores) || modal.hardware.cores < 1) {
		toast.error('Cores must be an integer >= 1', toastConfig);
		return false;
	}

	if (!Number.isSafeInteger(modal.hardware.threads) || modal.hardware.threads < 1) {
		toast.error('Threads must be an integer >= 1', toastConfig);
		return false;
	}

	if (!Number.isSafeInteger(maxVCPUs) || maxVCPUs < 1) {
		toast.error('Unable to determine selected node CPU limit (hw.vmm.maxcpu)', toastConfig);
		return false;
	}

	const vcpus = modal.hardware.sockets * modal.hardware.cores * modal.hardware.threads;
	if (!checkCSMWrapCPUs(modal.advanced.bootRom, vcpus)) return false;
	if (vcpus > maxVCPUs) {
		toast.error(
			`Requested vCPU count of ${vcpus} exceeds the selected node limit of ${maxVCPUs} (hw.vmm.maxcpu)`,
			toastConfig
		);
		return false;
	}

	if (modal.hardware.memory < 1024 * 1024 * 128) {
		toast.error('Memory must be >= 128 MiB', toastConfig);
		return false;
	}

	if (modal.advanced.vncEnabled) {
		if (!isValidIPv4(modal.advanced.vncBind) && !isValidIPv6(modal.advanced.vncBind)) {
			toast.error('VNC bind IP must be a valid IPv4 or IPv6 address', toastConfig);
			return false;
		}

		if (modal.advanced.vncPort < 1 || modal.advanced.vncPort > 65535) {
			toast.error('VNC port must be between 1 and 65535', toastConfig);
			return false;
		}

		if (modal.advanced.vncPassword.includes(',')) {
			toast.error('VNC password cannot contain commas', toastConfig);
			return false;
		}

		if (modal.advanced.vncResolution === '') {
			toast.error('No VNC resolution selected', toastConfig);
			return false;
		}
	}

	if (
		(modal.advanced.cloudInit.data && !modal.advanced.cloudInit.metadata) ||
		(!modal.advanced.cloudInit.data && modal.advanced.cloudInit.metadata)
	) {
		toast.error('Cloud-Init user and meta data required if enabled', toastConfig);
		return false;
	}

	if (modal.advanced.cloudInit.enabled) {
		if (!modal.advanced.cloudInit.data || !modal.advanced.cloudInit.metadata) {
			toast.error('Cloud-Init user and meta data required if enabled', toastConfig);
			return false;
		}

		if (modal.storage.iso === '' || modal.storage.iso.toLowerCase() === 'none') {
			toast.error('Cloud-Init requires installation media', toastConfig);
			return false;
		}

		const initImage = downloads.find(
			(download) => download.uType === 'cloud-init' && download.uuid === modal.storage.iso
		);
		if (!initImage) {
			toast.error('Selected installation media is not a valid Cloud-Init image', toastConfig);
			return false;
		}

		if (modal.storage.type === 'none') {
			toast.error('Cloud-Init requires a storage device', toastConfig);
			return false;
		}
	}

	return true;
}

function toVMCreateErrorText(error: APIResponse['error']): string {
	if (typeof error === 'string') {
		return error;
	}

	if (Array.isArray(error)) {
		return error.join(' ');
	}

	return '';
}

const vmCreateErrorMessageByCode: Record<string, string> = {
	calculated_core_out_of_range: 'A pinned core is not on the selected node',
	cluster_consensus_unavailable: 'The cluster is not ready yet. Try again in a moment',
	core_conflict: 'A pinned core is already used by another VM',
	core_index_out_of_range: 'A pinned core is not on the selected node',
	cpu_pinning_exceeds_logical_cores: 'More cores are pinned than the selected node has',
	cpu_pinning_exceeds_total_vcpus: 'More cores are pinned than the VM has vCPUs',
	cpu_sockets_cores_threads_must_be_greater_than_1: 'Sockets, cores and threads must be at least 1',
	cpu_topology_must_be_positive: 'Sockets, cores and threads must be at least 1',
	cpu_topology_overflow: 'The CPU topology has too many vCPUs',
	csmwrap_only_available_on_amd64: 'UEFI + CSMWrap is only available on amd64 nodes',
	csmwrap_pci_slot_in_use:
		'A passthrough device or Bhyve option uses the PCI slot UEFI + CSMWrap needs',
	csmwrap_requires_two_vcpus: 'CSMWrap requires at least 2 vCPUs',
	disk_size_must_be_greater_than_128mb: 'Disk size must be >= 128 MiB',
	duplicate_core_across_sockets: 'A core is pinned more than once',
	duplicate_core_within_socket: 'A core is pinned more than once',
	duplicate_socket_in_request: 'A socket is listed more than once in CPU pinning',
	empty_core_list_for_socket: 'A pinned socket has no cores selected',
	failed_to_inspect_manual_switch_vlan_state:
		'Could not read the VLAN state of the selected switch',
	filtered_switch_qinq_unsupported: 'The selected switch uses QinQ, which Sylve does not support',
	filtered_switch_vm_default_access_vlan_required:
		'The selected switch filters VLANs but has no default access VLAN. Set one in Network › Switches',
	guest_identity_claim_conflict: 'Another node is claiming this guest ID right now. Try again',
	guest_identity_cluster_formation_in_progress:
		'The cluster is not ready yet. Try again in a moment',
	invalid_boot_rom: 'Select one of the listed boot ROMs',
	invalid_description: 'Description must be 1024 bytes or fewer',
	invalid_mac_object_type: 'The selected MAC object is not a MAC address object',
	invalid_rid: 'VM ID must be between 1 and 9999',
	mac_object_has_no_entries: 'The selected MAC object has no address',
	mac_object_not_found: 'The selected MAC object no longer exists',
	memory_limit_exceeds_host_capacity:
		'Memory is more than the selected node can give; at least 1 GiB stays reserved for the host',
	memory_must_be_greater_than_128mb: 'Memory must be >= 128 MiB',
	no_vnc_resolution_selected: 'No VNC resolution selected',
	passthrough_device_does_not_exist: 'A selected passthrough device is no longer set up',
	replication_lease_not_owned: 'Another node owns this guest ID right now',
	socket_capacity_exceeded: 'More cores are pinned on a socket than it has',
	socket_index_out_of_range: 'A pinned socket is not on the selected node',
	start_order_must_be_greater_than_or_equal_to_0: 'Startup/shutdown order must be 0 or more',
	vnc_password_cannot_contain_commas: 'VNC password cannot contain commas',
	vnc_port_must_be_between_1_and_65535: 'VNC port must be between 1 and 65535',
	cloud_init_data_missing: 'Cloud-Init requires both user-data and metadata',
	cloud_init_requires_iso: 'Cloud-Init requires an installation media image',
	cloud_init_requires_storage: 'Cloud-Init requires a VM storage device',
	invalid_cloud_init_yaml: 'Cloud-Init YAML is invalid. Verify user-data and metadata syntax',
	invalid_iso_or_image_format:
		'Invalid or unsupported ISO/image format. Verify the selected media file',
	invalid_vnc_bind_ip: 'VNC bind IP must be a valid IPv4 or IPv6 address',
	invalid_vm_name: 'Invalid VM name. Use letters, digits, hyphens and underscores',
	guest_id_already_in_use:
		'This numeric guest ID is already used by a VM or jail. Choose a different ID',
	guest_identity_inventory_conflict:
		'Existing VM/jail ID conflicts must be resolved before creating another guest',
	guest_identity_inventory_scan_failed:
		'Could not check local VM and jail IDs. Check the server logs and retry',
	guest_identity_inventory_unavailable:
		'Could not verify guest IDs on every cluster node. Check node health and retry',
	iso_or_image_not_found: 'Selected ISO/image could not be found or resolved on disk',
	unsupported_download_type:
		'Selected media source type is unsupported. Re-import the image as HTTP/path/torrent download',
	uboot_only_available_on_arm64:
		'U-Boot firmware is only available on ARM64 nodes. Select UEFI or None',
	uefi_firmware_not_available_on_arm64:
		'UEFI firmware is not available on ARM64 nodes. Select U-Boot or None',
	mac_object_already_in_use: 'Selected MAC object is already in use by another guest',
	media_not_cloud_init_capable: 'Selected media is not marked as cloud-init capable',
	no_emulation_type_selected: 'No storage emulation type selected',
	no_switch_emulation_type_selected: 'No network emulation type selected',
	pool_not_found: 'Selected storage pool was not found',
	rid_or_name_already_in_use: 'VM ID or name already exists. Choose a different value',
	storage_size_greater_than_available: 'Requested storage size is larger than available pool space',
	switch_not_found: 'Selected network switch was not found. Refresh and select a valid switch',
	vm_create_database_failure: 'Failed to persist VM metadata in the database',
	vm_create_dependency_not_ready:
		'Required VM dependencies are not ready (libvirt/ZFS/system services)',
	vm_create_runtime_failure: 'VM provisioning failed while applying runtime resources',
	vm_create_stale_artifacts_detected:
		'Stale VM artifacts were found for this ID. Clean up leftovers before retrying',
	vm_cpu_limit_unavailable: 'Unable to determine selected node CPU limit (hw.vmm.maxcpu)',
	vm_id_already_exists:
		'VM ID already exists in libvirt. Choose a different ID or clean up the existing domain',
	vm_vcpu_limit_exceeded: 'Requested vCPUs exceed the selected node limit (hw.vmm.maxcpu)',
	vnc_port_already_in_use_by_another_service:
		'VNC port is already used by another service. Choose a different port',
	vnc_port_already_in_use_by_another_vm:
		'VNC port is already used by another VM. Choose a different port'
};

export function getVMCreateErrorCode(response: Pick<APIResponse, 'message' | 'error'>): string {
	const backendCode =
		typeof response.message === 'string' ? response.message.trim().toLowerCase() : '';
	if (backendCode !== '' && backendCode !== 'failed_to_create') {
		return backendCode;
	}

	const errorText = toVMCreateErrorText(response.error).toLowerCase();
	if (errorText === '') {
		return 'failed_to_create_vm';
	}

	if (errorText.includes('exists=true, allowed=false')) {
		return 'invalid_iso_or_image_format';
	}

	if (errorText.includes('failed to define vm domain') && errorText.includes('already exists')) {
		return 'vm_id_already_exists';
	}

	const fallbackMatchers: Record<string, string> = {
		cloud_init_media_not_resolvable: 'iso_or_image_not_found',
		failed_to_create_lv_vm: 'vm_create_runtime_failure',
		failed_to_create_vm_with_associations: 'vm_create_database_failure',
		failed_to_fetch_iso_for_cloud_init_validation: 'iso_or_image_not_found',
		failed_to_find_download: 'iso_or_image_not_found',
		failed_to_find_iso: 'iso_or_image_not_found',
		failed_to_find_iso_by_uuid: 'iso_or_image_not_found',
		image_not_resolvable: 'iso_or_image_not_found',
		iso_or_img_not_found: 'iso_or_image_not_found'
	};

	for (const [needle, mappedCode] of Object.entries(fallbackMatchers)) {
		if (errorText.includes(needle)) {
			return mappedCode;
		}
	}

	return 'failed_to_create_vm';
}

export function getVMCreateErrorMessage(response: Pick<APIResponse, 'message' | 'error'>): string {
	const code = getVMCreateErrorCode(response);

	if (code.startsWith('no_pool_selected_for_')) {
		return 'No storage pool selected for the chosen storage type';
	}

	if (code.startsWith('size_should_be_at_least_')) {
		return 'Requested storage size is below the minimum supported size';
	}

	if (!vmCreateErrorMessageByCode[code] && code.startsWith('csmwrap_')) {
		return 'UEFI + CSMWrap could not be prepared on the selected node, check backend logs for details';
	}

	return vmCreateErrorMessageByCode[code] || 'Failed to create VM, check backend logs for details';
}

export function getNextGuestId(clusterNodes: ClusterNode[]): number {
	let maxId = 0;

	for (const node of clusterNodes) {
		if (Array.isArray(node.guestIDs) && node.guestIDs.length > 0) {
			const currentMax = Math.max(...node.guestIDs);
			if (currentMax > maxId) {
				maxId = currentMax;
			}
		}
	}

	return maxId === 0 ? 100 : maxId + 1;
}

export function getVMIconByGaId(id: string): string {
	switch (id) {
		case 'debian':
			return 'icon-[mdi--debian]';
		case 'openwrt':
			return 'icon-[simple-icons--openwrt]';
		case 'ubuntu':
			return 'icon-[mdi--ubuntu]';
		case 'fedora':
			return 'icon-[mdi--fedora]';
		case 'rhel':
			return 'icon-[mdi--redhat]';
		case 'centos':
			return 'icon-[mdi--centos]';
		case 'arch':
			return 'icon-[mdi--arch]';
		case 'alpine':
			return 'icon-[file-icons--alpine-linux]';
		case 'freebsd':
			return 'icon-[mdi--freebsd]';
		case 'openbsd':
			return 'icon-[file-icons--openbsd]';
		case 'mswindows':
			return 'icon-[ri--windows-fill]';
		case 'rocky':
			return 'icon-[simple-icons--rockylinux]';
		case 'slackware':
			return 'icon-[simple-icons--slackware]';
		case 'almalinux':
			return 'icon-[simple-icons--almalinux]';
		default:
			return 'icon-[carbon--unknown]';
	}

	return '';
}

export function vmStoragePools(vm: VM): string[] {
	const pools = new Set<string>();
	for (const storage of vm.storages || []) {
		const pool = (storage.pool || storage.dataset?.pool || '').trim();
		if (pool) {
			pools.add(pool);
		}
	}

	return [...pools];
}

export function vmBaseDataset(vm: VM): string {
	const pools = vmStoragePools(vm);
	if (pools.length > 0) {
		return `${pools[0]}/sylve/virtual-machines/${vm.rid}`;
	}

	for (const storage of vm.storages || []) {
		const datasetName = storage.dataset?.name || '';
		const match = datasetName.match(/^(.*\/virtual-machines\/\d+)(?:$|\/)/);
		if (match) {
			return match[1];
		}
	}

	return '';
}

const vmLifecycleBadgeStyles: Record<VMLifecycleAction, VMLifecycleBadgeStyle> = {
	start: {
		variant: 'outline',
		className: 'border-green-500/40 bg-green-500/10 text-green-700 dark:text-green-300',
		label: 'Start'
	},
	stop: {
		variant: 'outline',
		className: 'border-red-500/40 bg-red-500/10 text-red-700 dark:text-red-300',
		label: 'Stop'
	},
	shutdown: {
		variant: 'outline',
		className: 'border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-300',
		label: 'Shutdown'
	},
	reboot: {
		variant: 'outline',
		className: 'border-blue-500/40 bg-blue-500/10 text-blue-700 dark:text-blue-300',
		label: 'Reboot'
	}
};

export function getVMLifecycleBadgeStyle(action: string): VMLifecycleBadgeStyle {
	if (action in vmLifecycleBadgeStyles) {
		return vmLifecycleBadgeStyles[action as VMLifecycleAction];
	}

	return {
		variant: 'outline',
		className: 'text-muted-foreground',
		label: action ? action.charAt(0).toUpperCase() + action.slice(1) : 'Working'
	};
}

export async function removeStaleCacheByRID(rid: number, hostname: string): Promise<void> {
	const keys = [
		`vm-${rid}`,
		`simple-vm-${rid}`,
		`vm-domain-${rid}`,
		`vm-stats-${rid}`,
		`vm-qga-${rid}`,
		`vmDomain-${rid}`,
		`vm-${rid}-snapshots`,
		`vm-${rid}-logs`,
		`guest-stats-v2:vm:${rid}:bootstrap`,
		'vm-list',
		'vms',
		`simple-vm-list-${hostname}`,
		`vm-list-${hostname}`,
		'simple-vms'
	];

	await Promise.all(keys.map((key) => removeCache(key, hostname)));

	// Clear pre-hostname-scoping entries left by older browser sessions as well.
	await Promise.allSettled(keys.map((key) => kvStorage.removeItem(key)));
}
