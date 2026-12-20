<script lang="ts">
	import { handleAPIResponse } from '$lib/api/common';
	import {
		getFileAccounts,
		getFileProperties,
		getFileUsage,
		renameFileOrFolder,
		setFilePermissions
	} from '$lib/api/system/file-explorer';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import { Button } from '$lib/components/ui/button';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import CustomCheckbox from '$lib/components/ui/custom-input/checkbox.svelte';
	import CustomComboBox from '$lib/components/ui/custom-input/combobox.svelte';
	import CustomValueInput from '$lib/components/ui/custom-input/value.svelte';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { Label } from '$lib/components/ui/label/index.js';
	import * as Tabs from '$lib/components/ui/tabs/index.js';
	import type {
		FileAccount,
		FileAccounts,
		FileNode,
		FilePermissionsChange,
		FileProperties,
		FileUsage
	} from '$lib/types/system/file-explorer';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import {
		formatMode,
		nodeKindChar,
		parseMode,
		PERMISSION_BITS,
		PERMISSION_CLASSES,
		protectionReason,
		SPECIAL_BITS,
		symbolicMode
	} from '$lib/utils/explorer';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';

	interface Props {
		node: string;
		item: FileNode;
		onClose: () => void;
		onDone: () => void;
	}

	let { node, item, onClose, onDone }: Props = $props();

	const id = $props.id();
	const target = untrack(() => item);
	const current = target.id.split('/').pop() || target.id;
	const folder = target.type === 'folder';
	const measured = folder && !target.broken;
	const lifetime = new AbortController();
	onDestroy(() => lifetime.abort());

	let open = $state(false);
	let info = $state<FileProperties | null>(null);
	let usage = $state<FileUsage | null>(null);
	let usageFailed = $state(false);
	let accounts = $state<FileAccounts | null>(null);
	let comboOpen = $state({ owner: false, group: false });

	let name = $state(current);
	let owner = $state('');
	let group = $state('');
	let mode = $state(0);
	let modeText = $state('');
	let recursive = $state(false);
	let saving = $state(false);

	let base = $derived({
		owner: info?.owner ?? '',
		group: info?.group ?? '',
		mode: parseMode(info?.mode) ?? 0
	});
	let renameBlock = $derived(protectionReason(target.protected, target.mount));
	let permissionsBlock = $derived(
		target.link
			? 'This is a symbolic link. Change the item it points to instead.'
			: info?.permissionsProtected
				? protectionReason(info.permissionsProtected, target.mount)
				: ''
	);
	let locked = $derived(saving || Boolean(permissionsBlock));
	let recursiveBlock = $derived(
		info?.recursiveProtected ? protectionReason(info.recursiveProtected, target.mount) : ''
	);
	let trimmedName = $derived(name.trim());
	let nameProblem = $derived(
		!trimmedName
			? 'Enter a name'
			: trimmedName === '.' || trimmedName === '..' || trimmedName.includes('/')
				? 'Not a valid name'
				: ''
	);
	let modeValid = $derived(parseMode(modeText) !== null);
	let renamed = $derived(!renameBlock && trimmedName !== current);
	let permissionsChanged = $derived(
		!permissionsBlock &&
			(owner !== base.owner || group !== base.group || mode !== base.mode || recursive)
	);
	let invalid = $derived((renamed && Boolean(nameProblem)) || (permissionsChanged && !modeValid));

	function accountOptions(list: FileAccount[] | undefined, value: string) {
		const options = (list ?? []).map((account) => ({
			value: account.name,
			label: account.name === String(account.id) ? account.name : `${account.name} (${account.id})`
		}));
		if (value && !options.some((option) => option.value === value))
			options.unshift({ value, label: value });
		return options;
	}

	let userOptions = $derived(accountOptions(accounts?.users, owner));
	let groupOptions = $derived(accountOptions(accounts?.groups, group));

	type Row = { label: string; value: string; loading?: boolean };

	function measuring(label: string): Row {
		return usageFailed
			? { label, value: 'Could not be calculated' }
			: { label, value: 'Calculating...', loading: true };
	}

	function sizeLabel(bytes: number): string {
		return `${formatBytesBinary(bytes)} (${bytes.toLocaleString()} bytes)`;
	}

	let usageNotes = $derived(
		usage
			? [
					usage.mounts > 0
						? `excludes ${usage.mounts} mounted file ${usage.mounts === 1 ? 'system' : 'systems'}`
						: '',
					usage.unreadable > 0 ? `${usage.unreadable.toLocaleString()} could not be read` : ''
				]
					.filter(Boolean)
					.join(', ')
			: ''
	);

	let rows = $derived(
		(
			[
				{ label: 'Type', value: typeLabel() },
				{ label: 'Location', value: target.id },
				measured
					? usage
						? {
								label: 'Contents',
								value: `${usage.files.toLocaleString()} ${usage.files === 1 ? 'file' : 'files'}, ${usage.folders.toLocaleString()} ${usage.folders === 1 ? 'folder' : 'folders'}${usageNotes ? ` (${usageNotes})` : ''}`
							}
						: measuring('Contents')
					: null,
				measured
					? usage
						? { label: 'Size', value: sizeLabel(usage.bytes) }
						: measuring('Size')
					: !folder && !target.special && !target.broken
						? { label: 'Size', value: sizeLabel(target.size ?? 0) }
						: null,
				measured
					? usage
						? { label: 'Size on Disk', value: formatBytesBinary(usage.allocated) }
						: measuring('Size on Disk')
					: info?.allocated !== undefined
						? { label: 'Size on Disk', value: formatBytesBinary(info.allocated) }
						: null,
				target.link ? { label: 'Link Target', value: target.link } : null,
				target.mount ? { label: 'Mounted Here', value: target.mount } : null,
				{ label: 'Created', value: info?.created?.toLocaleString() ?? 'Not recorded' },
				{ label: 'Modified', value: (info?.date ?? target.date).toLocaleString() },
				{ label: 'Accessed', value: (info?.accessed ?? target.date).toLocaleString() }
			] as (Row | null)[]
		).filter((row): row is Row => row !== null)
	);

	function typeLabel(): string {
		if (target.broken) return 'Broken symbolic link';
		const kind = folder
			? 'Folder'
			: target.special === 'fifo'
				? 'FIFO'
				: target.special === 'socket'
					? 'Socket'
					: target.special === 'device'
						? 'Device'
						: 'File';
		return target.link ? `Symbolic link to ${kind.toLowerCase()}` : kind;
	}

	function ignoreCancellation(error: unknown) {
		if (!isRequestCancellation(error)) throw error;
	}

	async function load() {
		const signal = lifetime.signal;
		if (measured) {
			getFileUsage(target.id, node, signal)
				.then((result) => {
					if (isAPIResponse(result)) usageFailed = true;
					else usage = result;
				})
				.catch(ignoreCancellation);
		}
		const [result, list] = await Promise.all([
			getFileProperties(target.id, node, signal),
			getFileAccounts(node, signal)
		]);
		if (isAPIResponse(result)) {
			handleAPIResponse(result, { error: `Failed to read the properties of "${current}"` });
			onClose();
			return;
		}
		accounts = isAPIResponse(list) ? { users: [], groups: [] } : list;
		info = result;
		owner = result.owner ?? '';
		group = result.group ?? '';
		mode = parseMode(result.mode) ?? 0;
		modeText = result.mode ?? '';
		open = true;
	}
	load().catch(ignoreCancellation);

	function setBit(bit: number, on: boolean) {
		mode = on ? mode | bit : mode & ~bit;
		modeText = formatMode(mode);
	}

	function typeMode(value: string | number) {
		modeText = String(value);
		const parsed = parseMode(modeText);
		if (parsed !== null) mode = parsed;
	}

	async function copyPath() {
		try {
			await navigator.clipboard.writeText(target.id);
			toast.success('Path copied to clipboard', { position: 'bottom-center' });
		} catch {
			toast.error('Failed to copy the path', { position: 'bottom-center' });
		}
	}

	function close() {
		if (saving) return;
		open = false;
		onClose();
	}

	function permissionsChange(): FilePermissionsChange {
		if (recursive) return { owner, group, mode: formatMode(mode), recursive: true };
		return {
			owner: owner !== base.owner ? owner : undefined,
			group: group !== base.group ? group : undefined,
			mode: mode !== base.mode ? formatMode(mode) : undefined
		};
	}

	async function apply() {
		if (saving || invalid) return;
		if (!renamed && !permissionsChanged) {
			close();
			return;
		}
		saving = true;
		try {
			if (permissionsChanged) {
				const result = await setFilePermissions(
					target.id,
					permissionsChange(),
					node,
					lifetime.signal
				);
				if (isAPIResponse(result)) {
					handleAPIResponse(result, {
						error: `Failed to change the permissions of "${current}"`
					});
					onDone();
					return;
				}
				toast.success(
					recursive
						? `Permissions applied to ${result.updated.toLocaleString()} ${result.updated === 1 ? 'item' : 'items'}`
						: `Permissions of "${current}" changed`,
					{ position: 'bottom-center' }
				);
				if (result.failed > 0)
					toast.warning(
						`${result.failed.toLocaleString()} ${result.failed === 1 ? 'item' : 'items'} inside could not be changed`,
						{ position: 'bottom-center' }
					);
				if (result.mounts > 0)
					toast.info(
						`${result.mounts} mounted file ${result.mounts === 1 ? 'system was' : 'systems were'} skipped`,
						{ position: 'bottom-center' }
					);
				if (renamed) {
					recursive = false;
					const refreshed = await getFileProperties(target.id, node, lifetime.signal);
					if (!isAPIResponse(refreshed)) info = refreshed;
				}
			}
			if (renamed) {
				const response = await renameFileOrFolder(target.id, trimmedName, node);
				handleAPIResponse(response, {
					success: `Renamed to "${trimmedName}"`,
					error: `Failed to rename "${current}"`
				});
				if (response.status !== 'success') {
					onDone();
					return;
				}
			}
			saving = false;
			onDone();
			close();
		} catch (error) {
			if (!isRequestCancellation(error)) throw error;
		} finally {
			saving = false;
		}
	}
</script>

<Dialog.Root
	bind:open
	onOpenChange={(next) => {
		if (!next) close();
	}}
>
	<Dialog.Content
		onEscapeKeydown={(event) => {
			if (saving) event.preventDefault();
		}}
		aria-busy={saving}
		class="flex max-h-[90vh] flex-col gap-4 overflow-hidden p-6 lg:max-w-2xl"
		showCloseButton={!saving}
	>
		<Dialog.Header class="p-0">
			<Dialog.Title>
				<SpanWithIcon icon="icon-[lucide--info]" size="h-5 w-5" gap="gap-2" title="Properties" />
			</Dialog.Title>
			<Dialog.Description class="sr-only">Properties of {target.id}</Dialog.Description>
		</Dialog.Header>

		<Tabs.Root value="general" class="flex min-h-0 flex-1 flex-col overflow-hidden">
			<Tabs.List class="grid w-full grid-cols-2 p-0">
				<Tabs.Trigger class="border-b" value="general">General</Tabs.Trigger>
				<Tabs.Trigger class="border-b" value="permissions">Permissions</Tabs.Trigger>
			</Tabs.List>

			<div class="grid min-h-0 flex-1 overflow-y-auto">
				<Tabs.Content value="general">
					{#snippet child({ props })}
						<div
							{...props}
							hidden={false}
							inert={props['data-state'] === 'inactive'}
							class="col-start-1 row-start-1 space-y-4 outline-none data-[state=inactive]:pointer-events-none data-[state=inactive]:opacity-0"
						>
							<CustomValueInput
								label="Name"
								placeholder={current}
								bind:value={name}
								classes="space-y-1.5"
								disabled={saving || Boolean(renameBlock)}
								hint={renameBlock ? `${renameBlock} It cannot be renamed.` : ''}
							/>
							{#if renamed && nameProblem}
								<p class="text-destructive text-sm">{nameProblem}</p>
							{/if}

							<div class="divide-y rounded-md border text-sm">
								{#each rows as row (row.label)}
									<div class="grid grid-cols-[9rem_1fr] items-start gap-3 px-3 py-2">
										<span class="text-muted-foreground">{row.label}</span>
										<span class="flex min-w-0 items-start gap-2 break-all">
											{#if row.loading}
												<span class="text-muted-foreground flex min-w-0 flex-1 items-center gap-2">
													<span class="icon-[mdi--loading] h-4 w-4 shrink-0 animate-spin"></span>
													{row.value}
												</span>
											{:else}
												<span class="min-w-0 flex-1">{row.value}</span>
											{/if}
											{#if row.label === 'Location'}
												<Button
													variant="outline"
													size="icon"
													class="h-6 w-6 shrink-0"
													title="Copy path"
													onclick={copyPath}
												>
													<span class="icon-[lucide--copy] h-3.5 w-3.5"></span>
												</Button>
											{/if}
										</span>
									</div>
								{/each}
							</div>

							{#if renameBlock}
								<p class="bg-muted/40 rounded-md border px-3 py-2 text-sm">
									{renameBlock} It cannot be renamed, moved or deleted.
								</p>
							{/if}
						</div>
					{/snippet}
				</Tabs.Content>

				<Tabs.Content value="permissions">
					{#snippet child({ props })}
						<div
							{...props}
							hidden={false}
							inert={props['data-state'] === 'inactive'}
							class="col-start-1 row-start-1 space-y-4 outline-none data-[state=inactive]:pointer-events-none data-[state=inactive]:opacity-0"
						>
							{#if permissionsBlock}
								<p class="bg-muted/40 rounded-md border px-3 py-2 text-sm">
									{permissionsBlock} Its owner, group and permissions cannot be changed.
								</p>
							{/if}

							<div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
								<CustomComboBox
									bind:open={comboOpen.owner}
									label="Owner"
									placeholder="Select or type a user"
									bind:value={owner}
									data={userOptions}
									allowCustom
									disallowEmpty
									disabled={locked}
									classes="space-y-1"
									width="w-full"
								/>
								<CustomComboBox
									bind:open={comboOpen.group}
									label="Group"
									placeholder="Select or type a group"
									bind:value={group}
									data={groupOptions}
									allowCustom
									disallowEmpty
									disabled={locked}
									classes="space-y-1"
									width="w-full"
								/>
							</div>

							<div class="overflow-hidden rounded-md border">
								<table class="w-full text-sm">
									<thead class="bg-muted/50 text-muted-foreground">
										<tr>
											<th scope="col" class="px-3 py-2 text-left font-medium">Access</th>
											{#each PERMISSION_BITS as bit (bit.bit)}
												<th scope="col" class="w-20 px-2 py-2 text-center font-medium"
													>{bit.label}</th
												>
											{/each}
										</tr>
									</thead>
									<tbody class="divide-y">
										{#each PERMISSION_CLASSES as who (who.shift)}
											<tr>
												<th scope="row" class="px-3 py-2 text-left font-medium">
													{who.label}
													<span class="text-muted-foreground ml-1 font-normal">
														{who.shift === 6 ? owner : who.shift === 3 ? group : ''}
													</span>
												</th>
												{#each PERMISSION_BITS as bit (bit.bit)}
													{@const value = bit.bit << who.shift}
													<td class="px-2 py-2">
														<div class="flex justify-center">
															<Checkbox
																aria-label="{who.label} {bit.label}"
																checked={(mode & value) !== 0}
																disabled={locked}
																onCheckedChange={(checked) => setBit(value, checked === true)}
															/>
														</div>
													</td>
												{/each}
											</tr>
										{/each}
									</tbody>
								</table>
							</div>

							<div class="space-y-1.5">
								<div class="flex h-7 items-center gap-2">
									<Label for="{id}-mode" class="text-sm">Mode</Label>
									{#if modeValid}
										<span class="text-muted-foreground font-mono text-xs">
											{symbolicMode(mode, nodeKindChar(target))}
										</span>
									{:else}
										<span class="text-destructive text-xs">Use up to 4 octal digits, like 0755</span
										>
									{/if}
								</div>
								<Input
									id="{id}-mode"
									value={modeText}
									oninput={(event) => typeMode(event.currentTarget.value)}
									placeholder="0755"
									class="font-mono"
									inputmode="numeric"
									maxlength={4}
									autocomplete="off"
									spellcheck={false}
									disabled={locked}
									aria-invalid={modeValid ? undefined : true}
								/>
							</div>

							<div class="flex flex-wrap gap-x-6 gap-y-2">
								{#each SPECIAL_BITS as special (special.bit)}
									<div class="flex items-center gap-2">
										<Checkbox
											id="{id}-special-{special.bit}"
											checked={(mode & special.bit) !== 0}
											disabled={locked}
											onCheckedChange={(checked) => setBit(special.bit, checked === true)}
										/>
										<Label for="{id}-special-{special.bit}" class="text-sm font-medium">
											{special.label}
										</Label>
									</div>
								{/each}
							</div>

							{#if folder && !target.link}
								<CustomCheckbox
									label="Apply to all subfolders and files"
									bind:checked={recursive}
									disabled={locked || Boolean(recursiveBlock)}
									title={recursiveBlock ||
										'Gives everything inside the same owner and group, and makes the same permission changes to it. Execute is only added to folders and to files that are already executable. Other mounted file systems are skipped.'}
								/>
							{/if}
						</div>
					{/snippet}
				</Tabs.Content>
			</div>
		</Tabs.Root>

		<Dialog.Footer>
			<div class="flex items-center justify-end gap-3">
				<Button size="sm" class="h-8 w-full lg:w-28" disabled={saving || invalid} onclick={apply}>
					{#if saving}
						<span class="icon-[mdi--loading] mr-2 h-4 w-4 animate-spin"></span>
						Applying...
					{:else}
						OK
					{/if}
				</Button>
			</div>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
