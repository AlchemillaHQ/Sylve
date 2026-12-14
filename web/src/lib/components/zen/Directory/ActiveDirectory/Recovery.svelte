<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		exportDirectoryRecovery,
		getDirectoryRecoveryInfo,
		restoreDirectoryRecovery,
		rollbackDirectoryRecovery
	} from '$lib/api/directory-services';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import type { ActiveDirectory } from '$lib/types/directory-services';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { formatDirectoryServiceError } from '$lib/utils/directory-services';
	import { getAPIErrorText } from '$lib/utils/http';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import Segmented from '../../Containers/Spec/Segmented.svelte';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../VMs/VM/EditDialog.svelte';
	import { errorOf } from './ad';

	let {
		hostname,
		ad,
		onClose,
		onDone
	}: {
		hostname: string;
		ad: ActiveDirectory;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const MAX = 64 * 1024 * 1024;
	const id = $props.id();
	const host = untrack(() => hostname);
	const current = untrack(() => ad);
	let closed = false;

	let mode = $state<'backup' | 'restore'>('backup');
	let pending = $state(false);
	let loading = $state(true);
	let loadError = $state('');
	let name = $state('');
	let passphrase = $state('');
	let repeat = $state('');
	let file = $state.raw<File | null>(null);
	let allow = $state(false);
	let revealed = $state(false);
	let attempted = $state(false);
	let working = $state(false);
	let error = $state('');

	let bytes = $derived(new TextEncoder().encode(passphrase).length);
	let issues = $derived.by(() => {
		const result: Record<string, string> = {};
		if (name !== current.computerName)
			result.name = name ? `Type ${current.computerName}` : 'Required';
		if (!passphrase) result.passphrase = 'Required';
		else if (bytes < 12) result.passphrase = 'At least 12 characters';
		else if (bytes > 1024) result.passphrase = 'At most 1024 bytes';
		if (mode === 'backup' && passphrase && repeat !== passphrase) {
			result.repeat = repeat ? 'Doesn’t match' : 'Required';
		}
		if (mode === 'restore' && !pending) {
			if (!file) result.file = 'Required';
			else if (file.size > MAX) result.file = 'At most 64 MiB';
		}
		if (!allow) result.allow = 'Required';
		return result;
	});
	let valid = $derived(Object.keys(issues).length === 0);

	onMount(async () => {
		try {
			const info = await getDirectoryRecoveryInfo({ hostname: host });
			if (closed) return;
			pending = info.pending;
			if (pending) mode = 'restore';
		} catch (cause) {
			if (!closed) loadError = errorOf(cause);
		} finally {
			if (!closed) loading = false;
		}
	});

	onDestroy(() => {
		closed = true;
		passphrase = '';
		repeat = '';
	});

	function shown(field: string, input = ''): string {
		const issue = issues[field] ?? '';
		if (input && typing(`${id}-${input}`)) return '';
		return attempted ? issue : '';
	}

	function encode(data: Uint8Array): string {
		const chunks: string[] = [];
		for (let start = 0; start < data.length; start += 32768) {
			chunks.push(String.fromCharCode(...data.subarray(start, start + 32768)));
		}
		return btoa(chunks.join(''));
	}

	async function submit() {
		attempted = true;
		if (working || loading || loadError || !valid) return;
		working = true;
		error = '';
		try {
			if (mode === 'backup') {
				const result = await exportDirectoryRecovery(passphrase, name, allow, { hostname: host });
				if (closed) return;
				const data = Uint8Array.from(atob(result.file), (value) => value.charCodeAt(0));
				const url = URL.createObjectURL(new Blob([data], { type: 'application/octet-stream' }));
				const link = Object.assign(document.createElement('a'), {
					href: url,
					download: `sylve-ad-${current.computerName.toLowerCase()}-${new Date().toISOString().slice(0, 10)}.sylve-ad`
				});
				link.click();
				URL.revokeObjectURL(url);
				toast.success('Downloaded the encrypted backup', {
					description: 'Keep it and its passphrase in separate safe places.',
					position: 'bottom-center'
				});
				onDone();
				if (result.warning) {
					error = formatDirectoryServiceError(result.warning);
					return;
				}
			} else {
				const encoded = !pending && file ? encode(new Uint8Array(await file.arrayBuffer())) : '';
				if (closed) return;
				const result = pending
					? await rollbackDirectoryRecovery(passphrase, name, allow, { hostname: host })
					: await restoreDirectoryRecovery(passphrase, name, encoded, allow, { hostname: host });
				if (closed) return;
				onDone();
				if (result.status === 'error') {
					error = formatDirectoryServiceError(getAPIErrorText(result));
					pending = await getDirectoryRecoveryInfo({ hostname: host })
						.then((info) => info.pending)
						.catch(() => pending);
					return;
				}
				toast.success(pending ? 'Rolled back the interrupted restore' : 'Restored the backup', {
					description:
						'Samba and Winbind are running again if they were before. Check the connection.',
					position: 'bottom-center'
				});
			}
			onClose();
		} catch (cause) {
			if (!closed) {
				onDone();
				error = errorOf(cause);
			}
		} finally {
			if (!closed) {
				working = false;
				passphrase = '';
				repeat = '';
			}
		}
	}
</script>

{#snippet secret(field: 'passphrase' | 'repeat', label: string, help: string)}
	<FieldBlock id="{id}-{field}" {label} {help} error={shown(field, field)}>
		<div class="flex items-center gap-2">
			<Input
				id="{id}-{field}"
				type={revealed ? 'text' : 'password'}
				value={field === 'passphrase' ? passphrase : repeat}
				placeholder={label}
				autocomplete="new-password"
				spellcheck="false"
				class="min-w-0 flex-1"
				disabled={working || loading}
				oninput={(event) => {
					if (field === 'passphrase') passphrase = event.currentTarget.value;
					else repeat = event.currentTarget.value;
				}}
				aria-invalid={shown(field) ? true : undefined}
			/>
			{#if field === 'passphrase'}
				<Button
					type="button"
					variant="outline"
					size="icon"
					class="size-9 shrink-0"
					disabled={working || loading}
					onclick={() => (revealed = !revealed)}
					aria-label={revealed ? 'Hide passphrase' : 'Show passphrase'}
					aria-pressed={revealed}
				>
					<span
						class="{revealed ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
						aria-hidden="true"
					></span>
				</Button>
			{/if}
		</div>
	</FieldBlock>
{/snippet}

<EditDialog
	title="Directory Services Recovery"
	icon="icon-[lucide--archive-restore]"
	description="Back up or restore this node’s domain trust and ID mappings."
	saving={working}
	changed={!loading && !loadError && !(attempted && !valid)}
	error={error || loadError}
	destructive={mode === 'restore'}
	action={mode === 'backup' ? 'Download Backup' : pending ? 'Roll Back' : 'Restore Backup'}
	busy="Working…"
	onSubmit={() => void submit()}
	{onClose}
>
	{#if loading}
		<p class="text-muted-foreground text-sm" role="status">Loading…</p>
	{:else}
		<Segmented
			label="Recovery"
			options={[
				{ value: 'backup', label: 'Back Up' },
				{ value: 'restore', label: pending ? 'Roll Back' : 'Restore' }
			]}
			value={mode}
			disabled={working || pending}
			onChange={(value) => (mode = value as 'backup' | 'restore')}
		/>
		<div class="space-y-2 rounded-md border border-amber-500/40 px-3 py-2.5 text-sm leading-6">
			<p>
				Sylve stops Samba and Winbind while it works, so SMB clients are disconnected. Afterwards it
				starts only the services that were running before.
			</p>
			{#if pending}
				<p>
					A restore was interrupted. Enter the passphrase used for it to go back to how things were
					before.
				</p>
			{:else if mode === 'backup'}
				<p>
					The encrypted backup holds the machine trust, ID mapping databases, Kerberos keys and a
					snapshot of Sylve’s directory settings. It doesn’t include share data or the domain
					controller.
				</p>
			{:else}
				<p>
					A backup only restores onto this same node with the same settings, and the domain
					controller must be reachable to check the trust. It doesn’t rejoin the domain, change
					shares or file ACLs. Older credentials are refused.
				</p>
			{/if}
		</div>
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-name"
				label="Computer Name"
				help="Type {current.computerName} to confirm you mean this node."
				error={shown('name', 'name')}
				class={mode === 'backup' ? 'sm:col-span-2' : ''}
			>
				<Input
					id="{id}-name"
					bind:value={name}
					placeholder={current.computerName}
					autocomplete="off"
					spellcheck="false"
					class="font-mono"
					disabled={working}
					aria-invalid={shown('name') ? true : undefined}
				/>
			</FieldBlock>
			{@render secret(
				'passphrase',
				'Passphrase',
				mode === 'backup'
					? 'Encrypts the backup. At least 12 characters. Sylve doesn’t keep it, so store it somewhere safe.'
					: 'The passphrase the backup was made with.'
			)}
			{#if mode === 'backup'}
				{@render secret('repeat', 'Repeat Passphrase', 'Type the passphrase again.')}
			{/if}
		</div>
		{#if mode === 'restore' && !pending}
			<FieldBlock
				id="{id}-file"
				label="Backup File"
				help="An encrypted .sylve-ad file from Back Up, up to 64 MiB."
				error={shown('file')}
			>
				<div class="flex min-w-0 items-center gap-3">
					<label
						class="border-input hover:bg-accent hover:text-accent-foreground inline-flex h-9 shrink-0 cursor-pointer items-center gap-2 rounded-md border px-3 text-sm font-medium shadow-xs {working
							? 'pointer-events-none opacity-50'
							: ''}"
					>
						<span class="icon-[lucide--file-up] size-4" aria-hidden="true"></span>
						Choose File…
						<input
							id="{id}-file"
							type="file"
							class="sr-only"
							accept=".sylve-ad"
							disabled={working}
							onchange={(event) => {
								file = event.currentTarget.files?.[0] ?? null;
								event.currentTarget.value = '';
							}}
						/>
					</label>
					<span class="min-w-0 truncate text-sm {file ? '' : 'text-muted-foreground'}">
						{file ? `${file.name} · ${formatBytesBinary(file.size)}` : 'No file chosen'}
					</span>
				</div>
			</FieldBlock>
		{/if}
		<Toggle
			id="{id}-allow"
			label="Stop Samba and Winbind While It Works"
			help="Required. Recovery needs them stopped to keep the domain state consistent."
			checked={allow}
			disabled={working}
			onChange={(value) => (allow = value)}
		/>
		{#if shown('allow')}
			<p class="text-destructive -mt-2 text-xs">Turn this on to continue.</p>
		{/if}
	{/if}
</EditDialog>
