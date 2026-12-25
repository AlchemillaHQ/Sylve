<script lang="ts">
	import { createFileSystem } from '$lib/api/zfs/datasets';
	import SimpleSelect from '$lib/components/custom/SimpleSelect.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import CustomComboBox from '$lib/components/ui/custom-input/combobox.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import Input from '$lib/components/ui/input/input.svelte';
	import Label from '$lib/components/ui/label/label.svelte';
	import type { Dataset, GroupedByPool } from '$lib/types/zfs/dataset';
	import {
		normalizeSizeInputExact,
		parseSizeInputToBytes,
		toZfsBytesString
	} from '$lib/utils/bytes';
	import { handleAPIError } from '$lib/utils/http';
	import { generateZFSEncryptionKey, isValidDatasetName } from '$lib/utils/zfs';
	import { createFSProps } from '$lib/utils/zfs/dataset/fs';
	import { watch } from 'runed';
	import { toast } from 'svelte-sonner';

	interface Props {
		open: boolean;
		datasets: Dataset[];
		grouped: GroupedByPool[];
		reload?: boolean;
	}

	let { open = $bindable(), datasets, grouped, reload = $bindable() }: Props = $props();
	let parents = $derived.by(() => {
		let options = [] as { label: string; value: string }[];
		for (const pool of grouped) {
			for (const fs of pool.filesystems) {
				options.push({
					label: fs.name,
					value: fs.name
				});
			}
		}

		options.sort((a, b) => {
			const aSize = a.label.length;
			const bSize = b.label.length;
			return aSize - bSize;
		});

		return options;
	});

	const INHERIT = 'inherit';
	const tunableKeys = [
		'atime',
		'checksum',
		'compression',
		'dedup',
		'aclinherit',
		'aclmode',
		'recordsize'
	] as const;
	type TunableKey = (typeof tunableKeys)[number];
	type Choice = { label: string; value: string };

	let options = {
		name: '',
		parent: {
			open: false,
			value: ''
		},
		atime: INHERIT,
		checksum: INHERIT,
		compression: INHERIT,
		dedup: INHERIT,
		encryption: 'off',
		encryptionKey: '',
		quota: '',
		aclinherit: INHERIT,
		aclmode: INHERIT,
		recordsize: INHERIT,
		mountpoint: '' as string | undefined
	};

	let zfsProperties = $state(createFSProps);
	let properties = $state(options);
	let compressionOpen = $state(false);

	let parentDataset = $derived(
		datasets.find((dataset) => dataset.name === properties.parent.value)
	);

	function withInherit(key: TunableKey, choices: Choice[]): Choice[] {
		const value = parentDataset?.properties?.[key];
		const shown = value ? (choices.find((choice) => choice.value === value)?.label ?? value) : '';
		return [{ label: shown ? `Inherit (${shown})` : 'Inherit', value: INHERIT }, ...choices];
	}

	let choices = $derived({
		atime: withInherit('atime', zfsProperties.atime),
		checksum: withInherit('checksum', zfsProperties.checksum),
		compression: withInherit('compression', zfsProperties.compression),
		dedup: withInherit('dedup', zfsProperties.dedup),
		aclinherit: withInherit('aclinherit', zfsProperties.aclInherit),
		aclmode: withInherit('aclmode', zfsProperties.aclMode),
		recordsize: withInherit('recordsize', zfsProperties.recordsize)
	});

	let remainingSpace = $state(0);

	function getParentAvailable(parentName: string): number {
		const parent = datasets.find((dataset) => dataset.name === parentName);
		return Number(parent?.available || 0);
	}

	function getParentEncryption(parentName: string): string {
		const parent = datasets.find((dataset) => dataset.name === parentName);
		return parent?.properties?.encryption || 'off';
	}

	let parentEncrypted = $derived.by(() => {
		const enc = getParentEncryption(properties.parent.value);
		return enc !== 'off' && enc !== '-' && enc !== 'none' && enc !== '';
	});

	let encryptionOptions = $derived.by(() => {
		if (parentEncrypted) {
			return [
				{ label: 'Inherit', value: 'inherit' },
				...zfsProperties.encryption.filter((option) => option.value !== 'off')
			];
		}
		return [...zfsProperties.encryption];
	});

	watch([() => properties.parent.value, () => properties.quota], ([parentValue, quotaValue]) => {
		const hasParent = parentValue.trim() !== '';
		remainingSpace = hasParent ? getParentAvailable(parentValue) : 0;

		if (quotaValue.trim() === '') {
			return;
		}

		const parsed = parseSizeInputToBytes(quotaValue);
		if (parsed === null) {
			return;
		}

		if (hasParent && parsed > remainingSpace) {
			const normalized = normalizeSizeInputExact(remainingSpace);
			if (normalized !== null && normalized !== properties.quota) {
				properties.quota = normalized;
			}
		}
	});

	watch([() => properties.parent.value], ([_parentValue]) => {
		if (!parentEncrypted && properties.encryption === 'inherit') {
			properties.encryption = 'off';
			properties.encryptionKey = '';
		} else if (parentEncrypted && properties.encryption === 'off') {
			properties.encryption = 'inherit';
		}
	});

	async function create() {
		if (!isValidDatasetName(properties.name)) {
			toast.error('Invalid name', {
				position: 'bottom-center'
			});
			return;
		}

		if (!properties.parent.value) {
			toast.error('No parent selected', {
				position: 'bottom-center'
			});
			return;
		}

		if (properties.encryption !== 'off' && properties.encryption !== 'inherit') {
			if (properties.encryptionKey === '') {
				toast.error('Encryption key is required', {
					position: 'bottom-center'
				});
				return;
			}
		}

		let quota = properties.quota;
		if (properties.quota !== '') {
			const parsed = parseSizeInputToBytes(properties.quota);
			if (parsed === null) {
				toast.error('Invalid quota size', {
					position: 'bottom-center'
				});
				return;
			}

			quota = toZfsBytesString(parsed);
		}

		const isInheriting = properties.encryption === 'inherit';

		const props: Record<string, string | undefined> = {
			quota: quota,
			mountpoint: properties.mountpoint || undefined
		};
		for (const key of tunableKeys) {
			if (properties[key] !== INHERIT) props[key] = properties[key];
		}

		if (!isInheriting) {
			props.encryption = properties.encryption;
			props.encryptionKey = properties.encryptionKey;
		}

		const response = await createFileSystem(properties.name, properties.parent.value, props);

		reload = true;

		if (response.status === 'error') {
			handleAPIError(response);
			toast.error('Failed to create filesystem', {
				position: 'bottom-center'
			});
			return;
		}

		let n = `${properties.parent.value}/${properties.name}`;
		toast.success(`File System ${n} created`, {
			position: 'bottom-center'
		});

		properties = options;
		open = false;
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content
		class="fixed left-1/2 top-1/2 max-h-[90vh] w-[80%] -translate-x-1/2 -translate-y-1/2 transform gap-0 overflow-visible overflow-y-auto p-5 transition-all duration-300 ease-in-out lg:max-w-3xl"
		showCloseButton={true}
		showResetButton={true}
		onReset={() => {
			properties = options;
		}}
		onClose={() => {
			properties = options;
			open = false;
		}}
	>
		<Dialog.Header class="p-0">
			<Dialog.Title>
				<SpanWithIcon
					icon="icon-[material-symbols--files]"
					size="h-5 w-5"
					gap="gap-2"
					title="Create Filesystem"
				/>
			</Dialog.Title>
		</Dialog.Header>

		<div class="mt-4 w-full">
			<div class="grid grid-cols-1 gap-4 lg:grid-cols-3">
				<input type="text" style="display:none;" name="dummy_username" />
				<input type="password" style="display:none;" name="dummy_password" />

				<div class="space-y-1">
					<Label for="name" class="flex h-7 items-center whitespace-nowrap text-sm">Name</Label>
					<Input
						type="text"
						id="name"
						placeholder="simple-filesystem"
						autocomplete="off"
						bind:value={properties.name}
					/>
				</div>

				<CustomComboBox
					bind:open={properties.parent.open}
					label="Parent"
					bind:value={properties.parent.value}
					data={parents}
					classes="flex-1 space-y-1"
					placeholder="Select parent"
					triggerWidth="w-full"
					width="w-full"
				></CustomComboBox>

				<SimpleSelect
					label="ATime"
					placeholder="Select ATime"
					options={choices.atime}
					bind:value={properties.atime}
					onChange={(value) => (properties.atime = value)}
					classes={{
						parent: 'flex-1 min-w-0 space-y-1',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 text-left'
					}}
				/>

				<SimpleSelect
					label="Checksum"
					placeholder="Select Checksum"
					options={choices.checksum}
					bind:value={properties.checksum}
					onChange={(value) => (properties.checksum = value)}
					classes={{
						parent: 'flex-1 min-w-0 space-y-1',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 text-left'
					}}
				/>

				<CustomComboBox
					bind:open={compressionOpen}
					label="Compression"
					bind:value={properties.compression}
					data={choices.compression}
					classes="space-y-1"
					placeholder="Select or type compression"
					triggerWidth="w-full"
					width="w-full"
					allowCustom={true}
				/>

				<SimpleSelect
					label="Deduplication"
					placeholder="Select Deduplication"
					options={choices.dedup}
					bind:value={properties.dedup}
					onChange={(value) => (properties.dedup = value)}
					classes={{
						parent: 'flex-1 min-w-0 space-y-1',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 text-left'
					}}
				/>

				<SimpleSelect
					label="Encryption"
					placeholder="Select Encryption"
					options={encryptionOptions}
					bind:value={properties.encryption}
					onChange={(value) => (properties.encryption = value)}
					classes={{
						parent: 'flex-1 min-w-0 space-y-1',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 text-left'
					}}
				/>

				{#if properties.encryption !== 'off' && properties.encryption !== 'inherit'}
					<div class="space-y-1">
						<Label class="flex h-7 items-center whitespace-nowrap text-sm">Passphrase</Label>
						<div class="flex w-full max-w-sm items-center space-x-2">
							<Input
								type="password"
								id="d-passphrase"
								placeholder="Enter or generate passphrase"
								class="w-full"
								autocomplete="off"
								bind:value={properties.encryptionKey}
								showPasswordOnFocus={true}
							/>

							<Button
								onclick={() => {
									properties.encryptionKey = generateZFSEncryptionKey();
								}}
							>
								<span
									role="button"
									tabindex="0"
									class="icon-[fad--random-2dice] h-6 w-6"
									onclick={() => {
										properties.encryptionKey = generateZFSEncryptionKey();
									}}
									onkeydown={(e) => {
										if (e.key === 'Enter' || e.key === ' ') {
											properties.encryptionKey = generateZFSEncryptionKey();
										}
									}}
								></span>
							</Button>
						</div>
					</div>
				{/if}

				<div class="space-y-1">
					<Label class="flex h-7 items-center whitespace-nowrap text-sm">Quota</Label>
					<Input
						type="text"
						class="w-full text-left"
						min="0"
						max={remainingSpace}
						bind:value={properties.quota}
						placeholder="256M (Empty for no quota)"
						onblur={() => {
							if (properties.quota === '') return;
							const normalized = normalizeSizeInputExact(properties.quota);
							if (normalized !== null) {
								properties.quota = normalized;
							}
						}}
					/>
				</div>

				<SimpleSelect
					label="ACL Inherit"
					placeholder="Select ACL Inherit"
					options={choices.aclinherit}
					bind:value={properties.aclinherit}
					onChange={(value) => (properties.aclinherit = value)}
					classes={{
						parent: 'flex-1 min-w-0 space-y-1',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 text-left'
					}}
				/>

				<SimpleSelect
					label="ACL Mode"
					placeholder="Select ACL Mode"
					options={choices.aclmode}
					bind:value={properties.aclmode}
					onChange={(value) => (properties.aclmode = value)}
					classes={{
						parent: 'flex-1 min-w-0 space-y-1',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 text-left'
					}}
				/>

				<SimpleSelect
					label="Record Size"
					placeholder="Select Record Size"
					options={choices.recordsize}
					bind:value={properties.recordsize}
					onChange={(value) => (properties.recordsize = value)}
					classes={{
						parent: 'flex-1 min-w-0 space-y-1',
						label: 'flex h-7 items-center whitespace-nowrap text-sm',
						trigger:
							'inline-flex h-9 w-full min-w-0 max-w-full items-center overflow-hidden px-3 text-left'
					}}
				/>

				<div class="space-y-1">
					<Label for="mountpoint" class="flex h-7 items-center whitespace-nowrap text-sm"
						>Custom Mount Point</Label
					>
					<Input
						type="text"
						id="mountpoint"
						placeholder="/custom/mountpoint"
						autocomplete="off"
						bind:value={properties.mountpoint}
					/>
				</div>
			</div>
		</div>

		<Dialog.Footer class="mt-4">
			<div class="flex items-center justify-end space-x-4">
				<Button
					size="sm"
					type="button"
					class="h-8 w-full lg:w-28"
					onclick={() => {
						create();
					}}
				>
					Create
				</Button>
			</div>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
