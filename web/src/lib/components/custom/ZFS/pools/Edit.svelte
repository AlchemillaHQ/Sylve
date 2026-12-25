<script lang="ts">
	import { editPool } from '$lib/api/zfs/pool';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea';
	import type { Disk, Partition } from '$lib/types/disk/disk';
	import type { Zpool } from '$lib/types/zfs/pool';
	import { deepSearchKey } from '$lib/utils/arr';
	import { parsePoolActionError } from '$lib/utils/zfs/pool.svelte';
	import { toast } from 'svelte-sonner';

	interface Props {
		open: boolean;
		pool: Zpool;
		usable: { disks: Disk[]; partitions: Partition[] };
		reload: boolean;
	}

	let { open = $bindable(), pool, usable, reload = $bindable() }: Props = $props();

	function devicePath(name: string): string {
		return name.startsWith('/dev/') ? name : `/dev/${name}`;
	}

	// svelte-ignore state_referenced_locally
	const currentSpares: string[] = Object.entries(pool.spares ?? {}).map(([key, spare]) =>
		devicePath(spare.path?.startsWith('/dev/') ? spare.path : spare.name || key)
	);

	let spares: string[] = $derived.by(() => {
		const uD: string[] = usable.disks
			.filter((disk) => disk.device !== 'da0' && disk.device !== 'cd0')
			.map((disk) => devicePath(disk.device));
		const uP: string[] = usable.partitions.map((partition) => devicePath(partition.name));

		return [...new Set([...currentSpares, ...uD, ...uP])];
	});

	function sameDevices(a: string[], b: string[]): boolean {
		return a.length === b.length && a.every((device) => b.includes(device));
	}

	let isRaid: boolean = $derived.by(() => {
		const names = deepSearchKey(pool, 'name');
		if (names.every((name) => typeof name === 'string')) {
			return names.some((name) => name.startsWith('raidz') || name.startsWith('mirror'));
		}

		return false;
	});

	// svelte-ignore state_referenced_locally
	let options = {
		autoexpand: pool.properties.autoexpand?.value || 'off',
		autotrim: pool.properties.autotrim?.value || 'off',
		delegation: pool.properties.delegation?.value || 'off',
		comment: pool.properties.comment?.value || '',
		failmode: pool.properties.failmode?.value || 'wait',
		autoreplace: pool.properties.autoreplace?.value || 'off',
		spares: [...currentSpares],
		editing: false
	};

	let properties = $state(options);

	async function edit() {
		if (properties.editing) return;

		properties.editing = true;

		const response = await editPool(
			pool.guid,
			{
				comment: properties.comment,
				autoexpand: properties.autoexpand,
				autotrim: properties.autotrim,
				delegation: properties.delegation,
				failmode: properties.failmode,
				autoreplace: properties.autoreplace
			},
			sameDevices(properties.spares, currentSpares) ? undefined : [...properties.spares]
		);

		reload = true;

		if (response.error) {
			toast.error(parsePoolActionError(response), {
				position: 'bottom-center'
			});

			properties.editing = false;
			return;
		}

		properties.editing = false;
		open = false;
		toast.success('Pool edited', {
			position: 'bottom-center'
		});
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="fixed top-1/2 left-1/2 max-h-[90vh] w-[80%] -translate-x-1/2 -translate-y-1/2 transform gap-0 overflow-visible overflow-y-auto p-5 transition-all duration-300 ease-in-out lg:max-w-2xl"
		onInteractOutside={() => {
			properties = options;
			open = false;
		}}
		showCloseButton={true}
		showResetButton={true}
		onClose={() => {
			properties = options;
			open = false;
		}}
		onReset={() => {
			properties = options;
		}}
	>
		<Dialog.Header class="p-0">
			<Dialog.Title class="text-left">
				<SpanWithIcon
					icon="icon-[mdi--database-edit]"
					size="h-5 w-5"
					gap="gap-2"
					title={`Edit ZFS Pool - ${pool.name}`}
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="mt-4 grid grid-cols-1 gap-4">
			<div class="grid grid-cols-1 gap-4 md:grid-cols-2">
				<SimpleSelect
					label="Auto Expand"
					placeholder="Select Auto Expand"
					options={[
						{ value: 'on', label: 'Yes' },
						{ value: 'off', label: 'No' }
					]}
					bind:value={properties.autoexpand}
					onChange={(value) => (properties.autoexpand = value)}
				/>

				<SimpleSelect
					label="Auto Trim"
					placeholder="Select Auto Trim"
					options={[
						{ value: 'on', label: 'Yes' },
						{ value: 'off', label: 'No' }
					]}
					bind:value={properties.autotrim}
					onChange={(value) => (properties.autotrim = value)}
				/>

				<SimpleSelect
					label="Delegation"
					placeholder="Select Delegation"
					options={[
						{ value: 'on', label: 'Yes' },
						{ value: 'off', label: 'No' }
					]}
					bind:value={properties.delegation}
					onChange={(value) => (properties.delegation = value)}
				/>

				<SimpleSelect
					label="Fail Mode"
					placeholder="Select Fail Mode"
					options={[
						{ value: 'continue', label: 'Continue' },
						{ value: 'wait', label: 'Wait' },
						{ value: 'panic', label: 'Panic' }
					]}
					bind:value={properties.failmode}
					onChange={(value) => (properties.failmode = value)}
				/>

				{#if properties.spares && isRaid}
					<div class="h-full space-y-1">
						<Label class="w-24 text-sm whitespace-nowrap">Spares</Label>
						<Select.Root
							type="multiple"
							bind:value={properties.spares}
							onValueChange={(value) => {
								properties.spares = value as string[];
							}}
						>
							<Select.Trigger class="w-full">
								{#if properties.spares.length > 0}
									<span>
										{properties.spares.join(', ')}
									</span>
								{:else}
									<span>Select spares</span>
								{/if}
							</Select.Trigger>
							<Select.Content>
								<Select.Group>
									{#each spares as spare (spare)}
										<Select.Item value={spare} label={spare}>
											{spare}
										</Select.Item>
									{/each}
								</Select.Group>
							</Select.Content>
						</Select.Root>
					</div>

					<SimpleSelect
						label="Auto Replace"
						placeholder="Select Auto Replace"
						options={[
							{ value: 'on', label: 'Yes' },
							{ value: 'off', label: 'No' }
						]}
						bind:value={properties.autoreplace}
						onChange={(value) => (properties.autoreplace = value)}
						disabled={properties.spares.length === 0}
						title={properties.spares.length === 0 ? 'Add spares to enable auto replace' : ''}
					/>
				{/if}
			</div>
		</div>

		<div class="mt-4 flex-1 space-y-1">
			<Label for="comment">Comment</Label>
			<Textarea
				id="comment"
				placeholder="Comments about the pool"
				bind:value={properties.comment}
			/>
		</div>

		<Dialog.Footer class="mt-4 flex justify-between gap-2">
			<div class="flex gap-2">
				<Button
					size="sm"
					class="h-8 w-full lg:w-28"
					onclick={() => {
						edit();
					}}
				>
					{#if properties.editing}
						<span class="icon-[mdi--loading] mr-1 h-4 w-4 animate-spin"></span>
					{:else}
						Edit
					{/if}
				</Button>
			</div>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
