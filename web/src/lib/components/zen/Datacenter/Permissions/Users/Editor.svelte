<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { logOut } from '$lib/api/auth';
	import { createUser, editUser, type UserPayload } from '$lib/api/auth/local';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { User } from '$lib/types/auth';
	import { isAPIResponse } from '$lib/utils/http';
	import { isReservedUsername, isValidEmail, isValidUsername } from '$lib/utils/string';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import Fact from '../../../VMs/VM/Fact.svelte';
	import { typing } from '../../../typing.svelte';
	import { errorText, technicalDetail } from '../../Backups/shared';
	import { displayName, isAdmin, userError } from '../access.svelte';

	let {
		user,
		users,
		node,
		clustered,
		self = false,
		realm = '',
		onClose,
		onDone
	}: {
		user?: User;
		users: User[];
		node: string;
		clustered: boolean;
		self?: boolean;
		realm?: string;
		onClose: () => void;
		onDone: () => void;
	} = $props();

	const id = $props.id();
	const original = untrack(() => user);
	const editing = original !== undefined;
	const external = original?.source === 'oidc';
	const admin = original !== undefined && isAdmin(original);

	let fullName = $state(original?.fullName ?? '');
	let username = $state(original?.username ?? '');
	let email = $state(original?.email ?? '');
	let password = $state('');
	let confirm = $state('');
	let guard = $state(original?.confirmGuestActions ?? false);
	let revealed = $state(false);
	let touched = $state({ username: false, email: false, password: false, confirm: false });
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let closed = false;

	onDestroy(() => (closed = true));

	let name = $derived(username.trim());
	let renamed = $derived(editing && name !== original?.username);
	let issues = $derived({
		username: usernameIssue(),
		email: email.trim() && !isValidEmail(email.trim()) ? 'Not a valid email address' : '',
		password: passwordIssue(),
		confirm: password && confirm !== password ? (confirm ? 'Doesn’t match' : 'Required') : ''
	});
	let invalid = $derived(Object.values(issues).some(Boolean));
	let changed = $derived(
		!editing ||
			fullName.trim() !== original?.fullName.trim() ||
			renamed ||
			email.trim() !== original?.email.trim() ||
			password !== '' ||
			guard !== original?.confirmGuestActions
	);
	let reauthenticate = $derived(self && (renamed || password !== ''));

	function usernameIssue(): string {
		if (external) return '';
		if (!name) return 'Required';
		if (editing && !renamed) return '';
		if (isReservedUsername(name)) return 'Reserved';
		if (!isValidUsername(name)) {
			return 'Use up to 32 lowercase letters, digits, - and _, starting with a letter or _; a $ may end it';
		}
		const taken = users.find((entry) => entry.id !== original?.id && entry.username === name);
		if (taken) return taken.source === 'pam' ? 'A PAM user has this name' : 'Already taken';
		return '';
	}

	function passwordIssue(): string {
		if (external) return '';
		if (!password) return editing ? '' : 'Required';
		const bytes = new TextEncoder().encode(password).length;
		if (bytes < 8) return 'At least 8 bytes';
		if (bytes > 72) return 'At most 72 bytes';
		return '';
	}

	function shown(field: keyof typeof issues): string {
		const issue = issues[field];
		if (typing(`${id}-${field}`)) return '';
		return attempted || (touched[field] && issue !== 'Required') ? issue : '';
	}

	function explain(response: Parameters<typeof errorText>[0], fallback: string): string {
		if (password && errorText(response).includes('permission_denied')) {
			return 'You can’t set this user’s password, because they have access you don’t.';
		}
		return userError(response, fallback);
	}

	async function submit() {
		attempted = true;
		if (saving || invalid || !changed) return;
		const fallback = editing ? 'The changes couldn’t be saved.' : 'The user couldn’t be created.';
		const payload: UserPayload = external
			? {
					username: original!.username,
					locked: original!.locked,
					confirmGuestActions: guard
				}
			: {
					fullName: fullName.trim(),
					username: name,
					email: email.trim(),
					password,
					confirmGuestActions: guard,
					...(editing ? { locked: original!.locked } : {})
				};
		const signOut = reauthenticate;
		const wasRenamed = renamed;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = editing
				? await editUser(original!.id, payload, { hostname: node, skipAuditLog: signOut })
				: await createUser(payload, { hostname: node });
			if (closed) return;
			if (isAPIResponse(response)) {
				saveError = explain(response, fallback);
				saveDetail = technicalDetail(response);
				return;
			}
			if (signOut) {
				await logOut(
					wasRenamed
						? 'Username changed. Please sign in again.'
						: 'Password changed. Please sign in again.'
				);
				return;
			}
			toast.success(
				editing ? `Saved ${fullName.trim() || name}` : `Created ${fullName.trim() || name}`,
				{ position: 'bottom-center' }
			);
			onDone();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet passwordField(field: 'password' | 'confirm', label: string, help: string)}
	{@const problem = shown(field)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem}>
		<div class="flex items-center gap-2">
			<Input
				id="{id}-{field}"
				type={revealed ? 'text' : 'password'}
				value={field === 'password' ? password : confirm}
				placeholder={field === 'password'
					? editing
						? 'Unchanged'
						: 'At Least 8 Characters'
					: editing && !password
						? 'Unchanged'
						: 'Type It Again'}
				autocomplete="new-password"
				spellcheck={false}
				disabled={saving}
				class="min-w-0 flex-1"
				oninput={(event) => {
					if (field === 'password') password = event.currentTarget.value;
					else confirm = event.currentTarget.value;
				}}
				onblur={() => (touched[field] = true)}
				aria-invalid={problem ? true : undefined}
				aria-describedby={problem ? `${id}-${field}-error` : undefined}
			/>
			{#if field === 'password'}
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
			{/if}
		</div>
	</FieldBlock>
{/snippet}

<EditDialog
	title={editing ? `Edit ${displayName(original!)}` : 'New User'}
	icon={editing ? 'icon-[lucide--user-pen]' : 'icon-[lucide--user-plus]'}
	description={editing ? 'Change this user’s details.' : 'Create a Sylve user.'}
	size="sm:max-w-xl"
	action={editing ? (reauthenticate ? 'Save and Sign In Again' : 'Save Changes') : 'Create User'}
	busy={editing ? 'Saving…' : 'Creating…'}
	{saving}
	{changed}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	{#if external}
		<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
			<Fact label="Username" value={original!.username} mono />
			<Fact label="Realm" value={realm} />
			<Fact label="Full Name" value={original!.fullName || '—'} muted={!original!.fullName} />
			<Fact label="Email" value={original!.email || '—'} muted={!original!.email} />
		</dl>
	{:else}
		<div class="grid gap-4 sm:grid-cols-2">
			<FieldBlock
				id="{id}-fullName"
				label="Full Name"
				help="Shown instead of the username across Sylve. Optional."
			>
				<Input
					id="{id}-fullName"
					value={fullName}
					placeholder="Optional"
					autocomplete="off"
					disabled={saving}
					oninput={(event) => (fullName = event.currentTarget.value)}
				/>
			</FieldBlock>
			<FieldBlock
				id="{id}-username"
				label="Username"
				help={admin
					? clustered
						? 'Each node has its own admin account. It can’t be renamed.'
						: 'The built-in account. It can’t be renamed.'
					: clustered && (!original || original.shared)
						? 'Used to sign in on any node in the cluster. Up to 32 lowercase letters, digits, - and _, starting with a letter or _; a $ may end it.'
						: 'Used to sign in. Up to 32 lowercase letters, digits, - and _, starting with a letter or _; a $ may end it.'}
				error={shown('username')}
			>
				{#if admin}
					<Tooltip.Root delayDuration={300}>
						<Tooltip.Trigger>
							{#snippet child({ props })}
								<div {...props} class="cursor-help">
									<Input
										id="{id}-username"
										value={username}
										disabled
										class="pointer-events-none"
										aria-describedby="{id}-username-locked"
									/>
									<span id="{id}-username-locked" class="sr-only">admin can’t be renamed</span>
								</div>
							{/snippet}
						</Tooltip.Trigger>
						<Tooltip.Content side="top" sideOffset={6} class="z-60">
							admin can’t be renamed
						</Tooltip.Content>
					</Tooltip.Root>
				{:else}
					<Input
						id="{id}-username"
						value={username}
						placeholder="Username"
						autocomplete="off"
						autocapitalize="none"
						spellcheck={false}
						disabled={saving}
						oninput={(event) => (username = event.currentTarget.value)}
						onblur={() => (touched.username = true)}
						aria-invalid={shown('username') ? true : undefined}
						aria-describedby={shown('username') ? `${id}-username-error` : undefined}
					/>
				{/if}
			</FieldBlock>
		</div>
		<FieldBlock
			id="{id}-email"
			label="Email"
			help="Optional. Shown in the user list."
			error={shown('email')}
		>
			<Input
				id="{id}-email"
				type="email"
				value={email}
				placeholder="Optional"
				autocomplete="off"
				spellcheck={false}
				disabled={saving}
				oninput={(event) => (email = event.currentTarget.value)}
				onblur={() => (touched.email = true)}
				aria-invalid={shown('email') ? true : undefined}
				aria-describedby={shown('email') ? `${id}-email-error` : undefined}
			/>
		</FieldBlock>
		<div class="grid gap-4 sm:grid-cols-2">
			{@render passwordField(
				'password',
				editing ? 'New Password' : 'Password',
				editing
					? self
						? 'Leave empty to keep your password. Changing it signs you out everywhere.'
						: 'Leave empty to keep their password. Changing it signs them out everywhere.'
					: '8 to 72 bytes. Most characters take one byte.'
			)}
			{@render passwordField('confirm', 'Confirm Password', 'Type the new password again.')}
		</div>
	{/if}
	<Toggle
		id="{id}-guard"
		label="Fat Finger Protection"
		help="Ask before stopping, shutting down or restarting a VM or jail."
		checked={guard}
		disabled={saving}
		onChange={(value) => (guard = value)}
	/>
</EditDialog>
