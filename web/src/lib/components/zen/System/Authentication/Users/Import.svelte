<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { importUser, listImportableUsers } from '$lib/api/auth/local';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import type { ImportableUnixUser } from '$lib/types/auth';
	import { isAPIResponse } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import { problemOf } from './users';

	let {
		hostname,
		onClose,
		onSaved
	}: {
		hostname: string;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const lifetime = new AbortController();

	let candidates = $state.raw<ImportableUnixUser[] | null>(null);
	let loadFailed = $state(false);
	let username = $state('');
	let password = $state('');
	let confirm = $state('');
	let revealed = $state(false);
	let guard = $state(false);
	let attempted = $state(false);
	let touched = $state({ password: false, confirm: false });
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let serverError = $state<{
		field: 'username' | 'password';
		message: string;
		value: string;
	} | null>(null);
	let closed = false;

	onDestroy(() => {
		closed = true;
		lifetime.abort();
	});

	async function load() {
		loadFailed = false;
		candidates = null;
		try {
			const result = await listImportableUsers({ hostname: host, signal: lifetime.signal });
			if (closed) return;
			if (isAPIResponse(result)) loadFailed = true;
			else candidates = result.sort((a, b) => a.username.localeCompare(b.username));
		} catch {
			if (!closed) loadFailed = true;
		}
	}

	void load();

	let chosen = $derived(candidates?.find((entry) => entry.username === username) ?? null);
	let snapshot = $derived(`${username}\n${password}`);
	let issues = $derived({
		username: username ? '' : 'Required',
		password: !password
			? ''
			: password.length < 8
				? 'At least 8 characters'
				: new TextEncoder().encode(password).length > 72
					? 'At most 72 bytes'
					: '',
		confirm: password && confirm !== password ? (confirm ? 'Doesn’t match' : 'Required') : ''
	});
	let valid = $derived(Object.values(issues).every((issue) => !issue));

	function problem(field: 'username' | 'password' | 'confirm'): string {
		if (serverError && field === serverError.field && serverError.value === snapshot) {
			return serverError.message;
		}
		const issue = issues[field];
		if (field !== 'username' && typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return field !== 'username' && touched[field] && issue !== 'Required' ? issue : '';
	}

	async function submit() {
		attempted = true;
		if (saving || !valid || !candidates) return;
		const value = snapshot;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = await importUser(
				{ username, password: password || undefined, confirmGuestActions: guard },
				{ hostname: host }
			);
			if (closed) return;
			if (isAPIResponse(response)) {
				const found = problemOf(response, `${username} couldn’t be imported.`);
				if (found.field === 'username' || found.field === 'password') {
					serverError = { field: found.field, message: found.message, value };
				} else {
					saveError = found.message;
					saveDetail = found.detail;
				}
				return;
			}
			toast.success(`Imported ${response.username}`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = `${username} couldn’t be imported.`;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

<EditDialog
	title="Import a Unix User"
	icon="icon-[lucide--user-round-plus]"
	description="Let an account that already exists on this node sign in to Sylve. Sylve leaves its Unix settings alone."
	size="sm:max-w-xl"
	action="Import User"
	busy="Importing…"
	{saving}
	changed={!(attempted && !valid)}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<FieldBlock
		id="{id}-username"
		label="Unix User"
		help="Accounts from UID 1000 up that aren’t in Sylve yet."
		error={problem('username')}
	>
		{#if loadFailed}
			<div class="flex items-center justify-between gap-3 rounded-md border px-3 py-2 text-sm">
				<span class="text-muted-foreground">The Unix users couldn’t be loaded.</span>
				<Button variant="outline" size="sm" onclick={() => void load()}>Try Again</Button>
			</div>
		{:else}
			<Select.Root
				type="single"
				value={username}
				disabled={saving || !candidates?.length}
				onValueChange={(value) => (username = value)}
			>
				<Select.Trigger
					id="{id}-username"
					class="bg-background h-9 w-full dark:hover:bg-input/30"
					aria-invalid={problem('username') ? true : undefined}
				>
					<span class="truncate {username ? 'font-mono' : 'text-muted-foreground'}">
						{candidates === null
							? 'Loading…'
							: !candidates.length
								? 'None Left to Import'
								: username || 'Choose a User'}
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each candidates ?? [] as entry (entry.username)}
						<Select.Item value={entry.username} label={entry.username}>
							<span class="font-mono">{entry.username}</span>
							<span class="text-muted-foreground ml-auto text-xs">UID {entry.uid}</span>
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
			{#if candidates && !candidates.length}
				<p class="text-muted-foreground mt-2 text-xs">
					Every account from UID 1000 up is already in Sylve.
				</p>
			{/if}
		{/if}
	</FieldBlock>
	{#if chosen}
		<dl class="bg-muted/40 grid gap-2 rounded-md border px-3 py-2.5 text-sm sm:grid-cols-2">
			<div class="min-w-0">
				<dt class="text-muted-foreground text-xs">Full Name</dt>
				<dd class="truncate">{chosen.fullName || 'None'}</dd>
			</div>
			<div class="min-w-0">
				<dt class="text-muted-foreground text-xs">UID / GID</dt>
				<dd class="font-mono text-xs leading-5">{chosen.uid} / {chosen.gid}</dd>
			</div>
			<div class="min-w-0">
				<dt class="text-muted-foreground text-xs">Home Directory</dt>
				<dd class="truncate font-mono text-xs leading-5">{chosen.homeDirectory}</dd>
			</div>
			<div class="min-w-0">
				<dt class="text-muted-foreground text-xs">Shell</dt>
				<dd class="truncate font-mono text-xs leading-5">{chosen.shell}</dd>
			</div>
		</dl>
	{/if}
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-password"
			label="Sylve Password"
			help="Leave it empty to sign in with their Unix password instead."
			error={problem('password')}
		>
			<div class="flex items-center gap-2">
				<Input
					id="{id}-password"
					type={revealed ? 'text' : 'password'}
					value={password}
					placeholder="Optional"
					autocomplete="new-password"
					spellcheck={false}
					disabled={saving}
					class="min-w-0 flex-1"
					oninput={(event) => (password = event.currentTarget.value)}
					onblur={() => (touched.password = true)}
					aria-invalid={problem('password') ? true : undefined}
				/>
				<Button
					type="button"
					variant="outline"
					size="icon"
					class="size-9 shrink-0"
					disabled={saving}
					onclick={() => (revealed = !revealed)}
					aria-label={revealed ? 'Hide passwords' : 'Show passwords'}
					aria-pressed={revealed}
				>
					<span
						class="{revealed ? 'icon-[lucide--eye-off]' : 'icon-[lucide--eye]'} size-4"
						aria-hidden="true"
					></span>
				</Button>
			</div>
		</FieldBlock>
		<FieldBlock
			id="{id}-confirm"
			label="Confirm Password"
			help="Type the password again."
			error={problem('confirm')}
		>
			<Input
				id="{id}-confirm"
				type={revealed ? 'text' : 'password'}
				value={confirm}
				placeholder={password ? 'Type It Again' : 'Optional'}
				autocomplete="new-password"
				spellcheck={false}
				disabled={saving}
				oninput={(event) => (confirm = event.currentTarget.value)}
				onblur={() => (touched.confirm = true)}
				aria-invalid={problem('confirm') ? true : undefined}
			/>
		</FieldBlock>
	</div>
	<Toggle
		id="{id}-guard"
		label="Fat Finger Protection"
		help="Ask before stopping, shutting down or restarting a VM or jail."
		checked={guard}
		disabled={saving}
		onChange={(value) => (guard = value)}
	/>
</EditDialog>
