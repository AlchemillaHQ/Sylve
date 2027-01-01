<script lang="ts">
	import CustomComboBox from '$lib/components/ui/custom-input/combobox.svelte';
	import type { Download } from '$lib/types/utilities/downloader';
	import type { Zpool } from '$lib/types/zfs/pool';
	import type { BootstrapEntry } from '$lib/types/jail/bootstrap';
	import type { Dataset } from '$lib/types/zfs/dataset';
	import type { CreateData } from '$lib/types/jail/jail';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import { allowed, nodePath } from '$lib/stores/permissions.svelte';
	import { fstabPlaceholder } from '$lib/utils/placeholders';
	import { toast } from 'svelte-sonner';
	import * as Select from '$lib/components/ui/select/index.js';
	import {
		fstabOutsideRoot,
		generateSimpleLinuxFSTab,
		resolveJailRootPreview
	} from '$lib/utils/jail/jail';
	import { watch } from 'runed';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import Bootstrap from './Bootstrap.svelte';

	interface Props {
		hostname?: string;
		ctId: number;
		pools: Zpool[];
		datasets: Dataset[];
		pool: string;
		downloads: Download[];
		bootstraps: BootstrapEntry[];
		bootstrapRefetch: boolean;
		base: string;
		fstab: string;
		source: 'base' | 'zfs';
		zfsSource: CreateData['storage']['zfsSource'];
		sourceDatasets: Dataset[];
		sourcesLoading: boolean;
		sourcesError: string;
	}

	let {
		hostname,
		ctId,
		pools,
		datasets,
		downloads,
		bootstraps,
		bootstrapRefetch = $bindable(),
		pool = $bindable(),
		base = $bindable(),
		fstab = $bindable(),
		source = $bindable(),
		zfsSource = $bindable(),
		sourceDatasets,
		sourcesLoading,
		sourcesError
	}: Props = $props();

	let bootstrapModalOpen = $state(false);
	let sourceOpen = $state(false);
	let datasetOpen = $state(false);
	let datasetOptions = $derived(
		sourceDatasets.map((dataset) => ({ label: dataset.name, value: dataset.name }))
	);
	let sourceMembers = $derived(
		datasets.filter(
			(dataset) =>
				zfsSource.dataset &&
				(dataset.name === zfsSource.dataset || dataset.name.startsWith(zfsSource.dataset + '/'))
		)
	);
	let sourceSize = $derived(sourceMembers.reduce((sum, dataset) => sum + dataset.referenced, 0));

	function selectSource(value: string | string[]) {
		if (value === 'zfs') {
			base = '';
		} else {
			zfsSource = { dataset: '', guid: '', rename: true };
		}
	}

	function selectDataset(value: string | string[]) {
		const dataset = sourceDatasets.find((dataset) => dataset.name === value);
		zfsSource = {
			dataset: dataset?.name || '',
			guid: dataset?.guid || '',
			rename: zfsSource.rename
		};
	}

	let poolOptions = $derived.by(() => {
		return pools.map((pool) => ({
			label: pool.name,
			value: pool.name
		}));
	});

	let baseOptions = $derived.by(() => {
		const downloadOpts = downloads
			.filter((download) => download.uType === 'base-rootfs' && download.status === 'done')
			.map((download) => ({
				label: download.name,
				value: download.uuid
			}));

		const bootstrapOpts = bootstraps
			.filter((b) => b.exists && b.status === 'completed')
			.map((b) => ({
				label: b.label,
				value: `bootstrap:${b.name}`,
				...(b.endOfLife ? { disabled: true, description: `Support ended on ${b.supportEnds}` } : {})
			}));

		return [...bootstrapOpts, ...downloadOpts];
	});

	let comboBoxes = $state({
		pool: {
			open: false,
			options: [] as { label: string; value: string }[]
		},
		base: {
			open: false,
			options: [] as { label: string; value: string }[]
		}
	});

	let disableBaseSelection = $derived(pool ? false : true);
	let enableFstabInput = $state(false);
	let jailRoot = $derived(resolveJailRootPreview(datasets, pool, ctId));
	let simpleLinuxAvailable = $derived(jailRoot !== null);
	let fstabMode = $state<'manual' | 'simple-linux'>('manual');

	watch([() => base, () => enableFstabInput], ([baseVal, fstabEnabled]) => {
		if (fstabEnabled && !baseVal && source !== 'zfs') {
			toast.warning('Select a base/rootfs to add FStab entries', {
				position: 'bottom-center'
			});
			enableFstabInput = false;
			fstabMode = 'manual';
			fstab = '';
		} else if (!fstabEnabled) {
			fstabMode = 'manual';
			fstab = '';
		}
	});

	function setFstabMode(value: string) {
		if (value === 'simple-linux') {
			if (!jailRoot) return;
			fstabMode = value;
			fstab = generateSimpleLinuxFSTab(jailRoot);
			return;
		}

		fstabMode = 'manual';
		fstab = '';
	}

	function markFstabManual() {
		fstabMode = 'manual';
	}

	watch([() => jailRoot, () => fstabMode], ([root, mode]) => {
		if (mode !== 'simple-linux') return;
		if (!root) {
			fstabMode = 'manual';
			fstab = '';
			return;
		}

		fstab = generateSimpleLinuxFSTab(root);
	});
</script>

<div class="flex flex-col gap-4 p-4">
	<CustomComboBox
		bind:open={sourceOpen}
		label="Source"
		bind:value={source}
		data={[
			{ label: 'Base / Bootstrap', value: 'base' },
			{
				label: 'Existing ZFS',
				value: 'zfs',
				...(allowed('Sys.Modify', nodePath(hostname ?? ''))
					? {}
					: { disabled: true, description: 'Needs Sys.Modify on this node' })
			}
		]}
		onValueChange={selectSource}
		disallowEmpty
		triggerWidth="w-full"
		width="w-full"
	/>
	<div class="grid grid-cols-2 gap-4">
		<CustomComboBox
			bind:open={comboBoxes.pool.open}
			label="Pool"
			bind:value={pool}
			data={poolOptions}
			classes="flex-1 space-y-1"
			placeholder="Select ZFS pool"
			triggerWidth="w-full"
			width="w-full"
		></CustomComboBox>

		{#if source === 'base'}
			<CustomComboBox
				bind:open={comboBoxes.base.open}
				label="Base"
				bind:value={base}
				data={baseOptions}
				classes="flex-1 space-y-1"
				placeholder="Select base"
				triggerWidth="w-full"
				width="w-full"
				disabled={disableBaseSelection}
				topRightButton={pool
					? {
							icon: 'icon-[mdi--download-box-outline]',
							tooltip: 'Bootstrap a base',
							function: async () => {
								bootstrapModalOpen = true;
								return '';
							}
						}
					: undefined}
			></CustomComboBox>
		{:else}
			<div
				class="min-w-0"
				title={!sourcesLoading && !sourcesError && sourceDatasets.length === 0
					? 'No eligible jail root datasets found. Registered jails, internal datasets, and unsupported roots are excluded.'
					: undefined}
			>
				<CustomComboBox
					bind:open={datasetOpen}
					label="Source Dataset"
					hint={!zfsSource.rename && sourceMembers.length > 0
						? `Referenced data estimate: ${formatBytesBinary(sourceSize)}. Actual copy size may differ.`
						: ''}
					value={zfsSource.dataset}
					data={datasetOptions}
					onValueChange={selectDataset}
					placeholder={sourcesLoading ? 'Loading source datasets…' : 'Select jail root dataset'}
					disabled={sourcesLoading || sourcesError !== '' || datasetOptions.length === 0}
					triggerWidth="w-full"
					width="w-full"
				/>
			</div>
		{/if}
	</div>
	{#if source === 'zfs'}
		{#if zfsSource.rename && zfsSource.dataset && pool && zfsSource.dataset.split('/')[0] !== pool}
			<p class="text-destructive text-xs" role="alert">
				Rename requires the source pool. Select that pool or uncheck Rename to copy instead.
			</p>
		{/if}
		{#if sourcesError}
			<p class="text-destructive text-xs" role="alert">{sourcesError}</p>
		{/if}
	{/if}
	<div class="grid grid-cols-2 gap-4">
		{#if source === 'zfs'}
			<CustomCheckbox label="Rename source dataset" bind:checked={zfsSource.rename} />
		{/if}
		<CustomCheckbox
			label="FStab Additions"
			bind:checked={enableFstabInput}
			classes="flex items-center gap-2"
		></CustomCheckbox>
	</div>

	{#if enableFstabInput}
		{@const outside = jailRoot ? fstabOutsideRoot(fstab, jailRoot) : null}
		<div>
			<CustomValueInput
				label="FStab Entries"
				placeholder={jailRoot ? `proc  ${jailRoot}/proc  procfs  rw  0  0` : fstabPlaceholder}
				type="textarea"
				textAreaClasses="min-h-40 text-xs/6"
				bind:value={fstab}
				classes="flex-1 space-y-1 text-xs/6 mb-2"
				onChange={markFstabManual}
			/>
			<p class="text-muted-foreground mb-2 text-xs">
				{#if jailRoot}
					Mount points are host paths inside the jail's root, {jailRoot}.
				{:else}
					Mount points are host paths inside the jail's root.
				{/if}
			</p>
			{#if outside}
				<p class="mb-2 text-xs text-red-500">
					Mount points are host paths, so {outside.mountPoint} would be mounted on the host. For the jail's
					{outside.mountPoint}, use {outside.suggested}.
				</p>
			{/if}

			<Select.Root type="single" value={fstabMode} onValueChange={setFstabMode}>
				<Select.Trigger class="h-8 w-full">
					{fstabMode === 'simple-linux' ? 'Simple Linux' : 'Manual'}
				</Select.Trigger>
				<Select.Content>
					<Select.Item value="simple-linux" disabled={!simpleLinuxAvailable}>
						Simple Linux
					</Select.Item>
					<Select.Item value="manual">Manual</Select.Item>
				</Select.Content>
			</Select.Root>
			{#if pool && !simpleLinuxAvailable}
				<p class="text-muted-foreground mt-2 text-xs">
					The Simple Linux preset is unavailable until this pool's managed jails mountpoint can be
					resolved.
				</p>
			{/if}
		</div>
	{/if}
</div>

<Bootstrap
	bind:open={bootstrapModalOpen}
	{pool}
	{hostname}
	onComplete={() => {
		bootstrapRefetch = true;
	}}
/>
