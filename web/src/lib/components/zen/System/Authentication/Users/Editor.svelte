<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { logOut } from '$lib/api/auth';
	import { createPamUser, editUser, getNextUID, type UserPayload } from '$lib/api/auth/local';
	import { Button } from '$lib/components/ui/button/index.js';
	import { Checkbox } from '$lib/components/ui/checkbox/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import * as Tooltip from '$lib/components/ui/tooltip/index.js';
	import type { Group, SambaAction, User } from '$lib/types/auth';
	import { isAPIResponse } from '$lib/utils/http';
	import { isReservedUsername, isValidEmail, isValidUsername } from '$lib/utils/string';
	import { onDestroy, tick, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { displayName } from '../../../Datacenter/Permissions/access.svelte';
	import { typing } from '../../../typing.svelte';
	import FieldBlock from '../../../VMs/Create/Field.svelte';
	import Toggle from '../../../VMs/Create/Toggle.svelte';
	import EditDialog from '../../../VMs/VM/EditDialog.svelte';
	import GroupPicker from './GroupPicker.svelte';
	import {
		auxOf,
		BITS,
		fingerprint,
		homeProblem,
		modeLabel,
		modeOf,
		NO_HOME,
		payloadOf,
		permsOf,
		primaryName,
		problemOf,
		SHELLS,
		systemHome,
		WHO,
		type Field
	} from './users';

	let {
		hostname,
		user,
		users,
		groups,
		doas,
		samba,
		self = false,
		onClose,
		onSaved
	}: {
		hostname: string;
		user?: User;
		users: User[];
		groups: Group[];
		doas: boolean;
		samba: boolean;
		self?: boolean;
		onClose: () => void;
		onSaved: () => void;
	} = $props();

	const id = $props.id();
	const host = untrack(() => hostname);
	const original = untrack(() => user);
	const editing = original !== undefined;
	const external = Boolean(original?.externallyManaged);
	const root = original?.username === 'root';
	const ORDER: Field[] = [
		'username',
		'email',
		'password',
		'confirm',
		'samba',
		'primary',
		'aux',
		'uid',
		'home',
		'perms',
		'shell',
		'ssh',
		'doas'
	];

	let username = $state(original?.username ?? '');
	let fullName = $state(original?.fullName ?? '');
	let email = $state(original?.email ?? '');
	let guard = $state(original?.confirmGuestActions ?? false);
	let password = $state('');
	let confirm = $state('');
	let revealed = $state(false);
	let createSamba = $state(false);
	let sambaAction = $state<SambaAction>('keep');
	let primary = $state(
		original
			? original.primaryGroupId == null
				? 'default'
				: String(original.primaryGroupId)
			: 'own'
	);
	let aux = $state<number[]>(original ? auxOf(original).map((group) => group.id) : []);
	let uid = $state(original ? String(original.uid) : '');
	let uidLoading = $state(!original);
	let home = $state(original && original.homeDirectory !== NO_HOME ? original.homeDirectory : '');
	let homeEdited = $state(editing);
	let perms = $state(permsOf(original?.homeDirPerms ?? 0o755));
	let shell = $state(original?.shell ?? '/bin/sh');
	let ssh = $state(original?.sshPublicKey ?? '');
	let passwordOn = $state(!(original?.disablePassword ?? false));
	let locked = $state(original?.locked ?? false);
	let doasOn = $state(original?.doasEnabled ?? false);

	let touched = $state<Partial<Record<Field, boolean>>>({});
	let attempted = $state(false);
	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});
	let closed = false;

	onDestroy(() => (closed = true));

	if (!original) {
		void getNextUID({ hostname: host })
			.then((result) => {
				if (closed || isAPIResponse(result)) return;
				if (!uid) uid = String(result.nextUID);
			})
			.catch(() => {})
			.finally(() => {
				if (!closed) uidLoading = false;
			});
	}

	const homeLock = external ? 'Managed outside Sylve' : root ? 'root’s home stays where it is' : '';
	let systemLock = $derived(
		!homeLock && editing && home === original?.homeDirectory && systemHome(home)
			? `${home} is a system folder, so Sylve can’t change this. Move the home first.`
			: ''
	);
	const unixLock = external ? 'Managed outside Sylve' : '';
	const uidLock = unixLock || (root ? 'root’s UID can’t change' : '');
	let primaryLock = $derived(
		unixLock || (root ? 'root’s primary group is always wheel' : '') || systemLock
	);
	let dependentLock = $derived(homeLock || systemLock);

	let name = $derived(username.trim());
	let mode = $derived(modeOf(perms));
	let own = $derived(groups.find((group) => group.name === name));
	let primaryChoices = $derived(
		groups.filter(
			(group) =>
				group.name !== 'sylve_g' && (!group.externallyManaged || String(group.id) === primary)
		)
	);
	let showDoas = $derived(doas && !external && !root);
	let pinned = $derived(root ? groups.find((group) => group.name === 'wheel')?.id : undefined);
	let shownAux = $derived(aux.filter((group) => group !== pinned));
	let auxChoices = $derived(
		groups
			.filter(
				(group) =>
					group.name !== 'sylve_g' &&
					group.id !== pinned &&
					String(group.id) !== primary &&
					(!group.externallyManaged || aux.includes(group.id))
			)
			.map((group) => ({ id: group.id, name: group.name }))
	);
	let shells = $derived(
		SHELLS.some((entry) => entry.path === shell)
			? SHELLS
			: [...SHELLS, { path: shell, label: shell }]
	);
	let primaryLabel = $derived(
		original && (root || external)
			? primaryName(original) || 'Set Outside Sylve'
			: primary === 'own'
				? `Their Own Group${name ? ` (${name})` : ''}`
				: primary === 'default'
					? 'Shared Sylve Group (sylve_g)'
					: (groups.find((group) => String(group.id) === primary)?.name ?? 'Choose a Group')
	);

	function build(): UserPayload {
		return {
			username: name,
			fullName: fullName.trim(),
			email: email.trim(),
			password,
			confirmGuestActions: guard,
			uid: Number(uid),
			shell,
			homeDirectory: home || NO_HOME,
			homeDirPerms: mode,
			sshPublicKey: ssh.trim(),
			disablePassword: !passwordOn,
			locked,
			doasEnabled: doasOn,
			newPrimaryGroup: primary === 'own',
			primaryGroupId: primary === 'own' || primary === 'default' ? undefined : Number(primary),
			auxGroupIds: [...aux],
			...(editing ? { sambaAction } : { createSamba })
		};
	}

	let snapshot = $derived(JSON.stringify(build()));
	let changed = $derived(
		!original ||
			password !== '' ||
			sambaAction !== 'keep' ||
			fingerprint(build()) !== fingerprint(payloadOf(original))
	);
	let signOut = $derived(
		self && (password !== '' || passwordOn === Boolean(original?.disablePassword))
	);

	let issues = $derived.by(() => {
		const found: Partial<Record<Field, string>> = {};
		if (!editing) {
			if (!name) found.username = 'Required';
			else if (isReservedUsername(name)) found.username = 'Reserved';
			else if (!isValidUsername(name))
				found.username = 'Use up to 32 lowercase letters, digits, - and _';
			else if (users.some((entry) => entry.username === name)) {
				found.username =
					users.find((entry) => entry.username === name)?.source === 'pam'
						? 'Already taken'
						: 'A Sylve user already has this name';
			}
		}
		if (email.trim() && !isValidEmail(email.trim())) found.email = 'Not a valid email address';
		if (!editing && !password) found.password = 'Required';
		else if (password && password.length < 8) found.password = 'At least 8 characters';
		else if (new TextEncoder().encode(password).length > 72) found.password = 'At most 72 bytes';
		else if (!password && original?.disablePassword && passwordOn)
			found.password = 'Required to turn password sign-in back on';
		else if (!password && sambaAction === 'upsert')
			found.password = 'Required to set up their Samba account';
		if (password && confirm !== password) found.confirm = confirm ? 'Doesn’t match' : 'Required';
		if (!uidLock && (!editing || uid !== String(original?.uid))) {
			const number = Number(uid);
			if (!uid.trim()) found.uid = uidLoading ? '' : 'Required';
			else if (!/^\d+$/.test(uid.trim()) || number < 1000 || number > 65533)
				found.uid = '1000 to 65533';
			else if (users.some((entry) => entry.id !== original?.id && entry.uid === number))
				found.uid = 'Already in use';
		}
		if (!homeLock && (!editing || home !== original?.homeDirectory)) {
			const issue = homeProblem(home, users, original?.id ?? null);
			if (issue) found.home = issue;
		}
		if (home && mode === 0) found.perms = 'Pick at least one';
		if (ssh.trim() && !home) found.ssh = 'Needs a home directory';
		return found;
	});
	let valid = $derived(Object.values(issues).every((issue) => !issue));

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === snapshot) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched[field] && issue !== 'Required' ? issue : '';
	}

	async function reveal() {
		await tick();
		const field = ORDER.find((entry) => problem(entry));
		const element = field ? document.getElementById(`${id}-${field}`) : null;
		element?.scrollIntoView({ block: 'center', behavior: 'smooth' });
		element?.focus({ preventScroll: true });
	}

	async function submit() {
		attempted = true;
		if (saving || uidLoading) return;
		if (!valid) {
			void reveal();
			return;
		}
		if (!changed) {
			onClose();
			return;
		}
		const fallback = editing ? 'The changes couldn’t be saved.' : 'The user couldn’t be created.';
		const payload = build();
		const value = snapshot;
		const leaving = signOut;
		saving = true;
		saveError = '';
		saveDetail = '';
		try {
			const response = original
				? await editUser(original.id, payload, { hostname: host, skipAuditLog: leaving })
				: await createPamUser(payload, { hostname: host });
			if (closed) return;
			if (isAPIResponse(response)) {
				const found = problemOf(response, fallback);
				if (found.field) {
					serverErrors[found.field] = { message: found.message, value };
					void reveal();
				} else {
					saveError = found.message;
					saveDetail = found.detail;
				}
				return;
			}
			if (leaving) {
				await logOut(
					password
						? 'Password changed. Please sign in again.'
						: 'Sign-in changed. Please sign in again.'
				);
				return;
			}
			const label = fullName.trim() || name;
			toast.success(editing ? `Saved ${label}` : `Created ${label}`, { position: 'bottom-center' });
			onSaved();
			onClose();
		} catch {
			if (!closed) saveError = fallback;
		} finally {
			if (!closed) saving = false;
		}
	}
</script>

{#snippet divider()}
	<div class="border-t" role="presentation"></div>
{/snippet}

{#snippet lockedInput(field: Field, value: string, reason: string, mono = false)}
	<Tooltip.Root delayDuration={300}>
		<Tooltip.Trigger>
			{#snippet child({ props })}
				<span {...props} class="block cursor-help">
					<Input
						id="{id}-{field}"
						{value}
						readonly
						aria-disabled="true"
						class="pointer-events-none opacity-50 {mono ? 'font-mono' : ''}"
					/>
					<span class="sr-only">({reason})</span>
				</span>
			{/snippet}
		</Tooltip.Trigger>
		<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-72 text-left"
			>{reason}</Tooltip.Content
		>
	</Tooltip.Root>
{/snippet}

{#snippet passwordField(field: 'password' | 'confirm', label: string, help: string)}
	{@const issue = problem(field)}
	<FieldBlock id="{id}-{field}" {label} {help} error={issue}>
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
				aria-invalid={issue ? true : undefined}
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
	title={original ? `Edit ${displayName(original)}` : 'New User'}
	icon={editing ? 'icon-[lucide--user-pen]' : 'icon-[lucide--user-plus]'}
	description={external
		? 'This account is managed outside Sylve. Only its Sylve settings can change here.'
		: editing
			? 'Change this Unix account and how it signs in.'
			: 'Create a Unix account on this node that can also sign in to Sylve.'}
	size="sm:max-w-2xl"
	action={editing ? (signOut ? 'Save and Sign In Again' : 'Save Changes') : 'Create User'}
	busy={editing ? 'Saving…' : 'Creating…'}
	{saving}
	changed={!(attempted && !valid)}
	error={saveError}
	detail={saveDetail}
	onSubmit={() => void submit()}
	{onClose}
>
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-username"
			label="Username"
			help="Their Unix name, used to sign in. Up to 32 lowercase letters, digits, - and _."
			error={problem('username')}
		>
			{#if editing}
				{@render lockedInput('username', username, 'Unix usernames can’t change', true)}
			{:else}
				<Input
					id="{id}-username"
					value={username}
					placeholder="Username"
					autocomplete="off"
					autocapitalize="none"
					spellcheck={false}
					class="font-mono placeholder:font-sans"
					disabled={saving}
					oninput={(event) => {
						username = event.currentTarget.value;
						if (!homeEdited) home = username.trim() ? `/home/${username.trim()}` : '';
					}}
					onblur={() => (touched.username = true)}
					aria-invalid={problem('username') ? true : undefined}
				/>
			{/if}
		</FieldBlock>
		<FieldBlock
			id="{id}-fullName"
			label="Full Name"
			help="Shown instead of the username across Sylve."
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
	</div>
	<FieldBlock id="{id}-email" label="Email" help="Shown in the user list." error={problem('email')}>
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
			aria-invalid={problem('email') ? true : undefined}
		/>
	</FieldBlock>

	{@render divider()}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render passwordField(
			'password',
			external ? 'Sylve Password' : editing ? 'New Password' : 'Password',
			external
				? 'Only for signing in to Sylve. Their Unix password is managed elsewhere.'
				: editing
					? 'Sets both their Unix and Sylve password. Leave empty to keep it.'
					: 'Their Unix and Sylve password. 8 to 72 characters.'
		)}
		{@render passwordField('confirm', 'Confirm Password', 'Type the password again.')}
	</div>
	{#if samba && !external}
		{#if editing}
			<FieldBlock
				id="{id}-samba"
				label="Samba Account"
				help="Lets them use SMB shares. Creating or updating it needs a new password."
				error={problem('samba')}
			>
				<Select.Root
					type="single"
					value={sambaAction}
					disabled={saving}
					onValueChange={(value) => (sambaAction = value as SambaAction)}
				>
					<Select.Trigger id="{id}-samba" class="bg-background h-9 w-full dark:hover:bg-input/30">
						{sambaAction === 'keep'
							? 'Leave As Is'
							: sambaAction === 'upsert'
								? 'Create or Update'
								: 'Remove'}
					</Select.Trigger>
					<Select.Content class="z-60">
						<Select.Item value="keep" label="Leave As Is">Leave As Is</Select.Item>
						<Select.Item value="upsert" label="Create or Update">Create or Update</Select.Item>
						<Select.Item value="remove" label="Remove">Remove</Select.Item>
					</Select.Content>
				</Select.Root>
			</FieldBlock>
		{:else}
			<Toggle
				id="{id}-samba"
				label="Create a Samba Account"
				help="Lets them use SMB shares with the same password."
				checked={createSamba}
				disabled={saving}
				onChange={(value) => (createSamba = value)}
			/>
			{#if problem('samba')}
				<p class="text-destructive -mt-2 text-xs">{problem('samba')}</p>
			{/if}
		{/if}
	{/if}

	{@render divider()}
	<div class="grid gap-4 sm:grid-cols-2">
		<FieldBlock
			id="{id}-primary"
			label="Primary Group"
			help="The group that owns the files they create."
			error={problem('primary')}
		>
			{#if primaryLock}
				{@render lockedInput('primary', primaryLabel, primaryLock)}
			{:else}
				<Select.Root
					type="single"
					value={primary}
					disabled={saving}
					onValueChange={(value) => {
						primary = value;
						aux = aux.filter((group) => String(group) !== value);
					}}
				>
					<Select.Trigger id="{id}-primary" class="bg-background h-9 w-full dark:hover:bg-input/30">
						<span class="truncate">{primaryLabel}</span>
					</Select.Trigger>
					<Select.Content class="z-60">
						{#if !own || !editing}
							<Select.Item value="own" label="Their Own Group">
								Their Own Group{name ? ` (${name})` : ''}
							</Select.Item>
						{/if}
						<Select.Item value="default" label="Shared Sylve Group">
							Shared Sylve Group (sylve_g)
						</Select.Item>
						{#if primaryChoices.length}
							<Select.Separator />
						{/if}
						{#each primaryChoices as group (group.id)}
							<Select.Item value={String(group.id)} label={group.name}>{group.name}</Select.Item>
						{/each}
					</Select.Content>
				</Select.Root>
			{/if}
		</FieldBlock>
		<FieldBlock
			id="{id}-aux"
			label="Other Groups"
			help="Extra groups they belong to, such as wheel."
			error={problem('aux')}
		>
			{#if unixLock}
				{@render lockedInput(
					'aux',
					groups
						.filter((group) => shownAux.includes(group.id))
						.map((group) => group.name)
						.sort((a, b) => a.localeCompare(b))
						.join(', ') || 'None',
					unixLock
				)}
			{:else}
				<GroupPicker
					id="{id}-aux"
					options={auxChoices}
					value={shownAux}
					disabled={saving}
					error={problem('aux')}
					onToggle={(group) =>
						(aux = aux.includes(group) ? aux.filter((entry) => entry !== group) : [...aux, group])}
				/>
			{/if}
		</FieldBlock>
	</div>

	{@render divider()}
	<div class="grid gap-4 sm:grid-cols-[8rem_minmax(0,1fr)]">
		<FieldBlock
			id="{id}-uid"
			label="UID"
			help="Their Unix user ID, from 1000 to 65533."
			error={problem('uid')}
		>
			{#if uidLock}
				{@render lockedInput('uid', uid, uidLock, true)}
			{:else}
				<Input
					id="{id}-uid"
					value={uid}
					placeholder={uidLoading ? 'Loading…' : 'UID'}
					inputmode="numeric"
					autocomplete="off"
					class="font-mono placeholder:font-sans"
					disabled={saving || uidLoading}
					oninput={(event) => (uid = event.currentTarget.value)}
					onblur={() => (touched.uid = true)}
					aria-invalid={problem('uid') ? true : undefined}
				/>
			{/if}
		</FieldBlock>
		<FieldBlock
			id="{id}-home"
			label="Home Directory"
			help="Created for them if it doesn’t exist. It has to be empty, outside system folders like /usr and /var. Leave it empty for no home."
			error={problem('home')}
		>
			{#if homeLock}
				{@render lockedInput('home', home || 'None', homeLock, true)}
			{:else}
				<Input
					id="{id}-home"
					value={home}
					placeholder="None"
					autocomplete="off"
					spellcheck={false}
					class="font-mono placeholder:font-sans"
					disabled={saving}
					oninput={(event) => {
						home = event.currentTarget.value;
						homeEdited = true;
					}}
					onblur={() => (touched.home = true)}
					aria-invalid={problem('home') ? true : undefined}
				/>
			{/if}
		</FieldBlock>
	</div>
	{#if home}
		<FieldBlock
			id="{id}-perms"
			label="Home Permissions"
			help="Who can read, write and open their home folder."
			note={modeLabel(mode)}
			error={problem('perms')}
			labelFor={false}
		>
			{@const permsLock = dependentLock}
			<div
				class="overflow-x-auto rounded-md border {permsLock ? 'cursor-help opacity-50' : ''}"
				title={permsLock || undefined}
			>
				<table class="w-full text-sm" aria-labelledby="{id}-perms-heading">
					<thead>
						<tr class="text-muted-foreground border-b text-xs">
							<th class="px-3 py-2 text-left font-normal"><span class="sr-only">Who</span></th>
							{#each BITS as bit (bit.key)}
								<th class="px-3 py-2 text-center font-normal">{bit.label}</th>
							{/each}
						</tr>
					</thead>
					<tbody class="divide-y">
						{#each WHO as who (who.key)}
							<tr>
								<th class="px-3 py-2 text-left font-medium">{who.label}</th>
								{#each BITS as bit (bit.key)}
									<td class="px-3 py-2 text-center">
										<Checkbox
											id={who.key === 'owner' && bit.key === 'read' ? `${id}-perms` : undefined}
											class="mx-auto"
											checked={perms[who.key][bit.key]}
											disabled={saving || Boolean(permsLock)}
											aria-label="{who.label} can {bit.label.toLowerCase()}"
											onCheckedChange={(value) => (perms[who.key][bit.key] = value === true)}
										/>
									</td>
								{/each}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</FieldBlock>
	{/if}
	<FieldBlock
		id="{id}-shell"
		label="Shell"
		help="What runs when they log in to the node."
		error={problem('shell')}
	>
		{#if unixLock}
			{@render lockedInput('shell', shell, unixLock, true)}
		{:else}
			<Select.Root
				type="single"
				value={shell}
				disabled={saving}
				onValueChange={(value) => (shell = value)}
			>
				<Select.Trigger id="{id}-shell" class="bg-background h-9 w-full dark:hover:bg-input/30">
					<span class="truncate">
						{shells.find((entry) => entry.path === shell)?.label ?? shell}
						<span class="text-muted-foreground font-mono text-xs">{shell}</span>
					</span>
				</Select.Trigger>
				<Select.Content class="z-60">
					{#each shells as entry (entry.path)}
						<Select.Item value={entry.path} label={entry.label}>
							{entry.label}
							<span class="text-muted-foreground ml-auto font-mono text-xs">{entry.path}</span>
						</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
		{/if}
	</FieldBlock>

	{@render divider()}
	<FieldBlock
		id="{id}-ssh"
		label="SSH Public Key"
		help="Lets them log in to the node over SSH with this key. Needs a home directory."
		error={problem('ssh')}
	>
		{#if unixLock || dependentLock}
			{@const reason = unixLock || dependentLock}
			<Tooltip.Root delayDuration={300}>
				<Tooltip.Trigger>
					{#snippet child({ props })}
						<span {...props} class="block cursor-help">
							<Textarea
								id="{id}-ssh"
								value={ssh}
								rows={3}
								readonly
								aria-disabled="true"
								placeholder="None"
								class="pointer-events-none font-mono text-xs opacity-50 placeholder:font-sans"
							/>
							<span class="sr-only">({reason})</span>
						</span>
					{/snippet}
				</Tooltip.Trigger>
				<Tooltip.Content side="top" sideOffset={6} class="z-60 max-w-72 text-left">
					{reason}
				</Tooltip.Content>
			</Tooltip.Root>
		{:else}
			<Textarea
				id="{id}-ssh"
				value={ssh}
				rows={3}
				placeholder="Optional"
				spellcheck={false}
				autocomplete="off"
				class="max-h-40 font-mono text-xs break-all placeholder:font-sans"
				disabled={saving}
				oninput={(event) => (ssh = event.currentTarget.value)}
				onblur={() => (touched.ssh = true)}
				aria-invalid={problem('ssh') ? true : undefined}
			/>
		{/if}
	</FieldBlock>
	<div class="grid gap-3 sm:grid-cols-2">
		<Toggle
			id="{id}-password-on"
			label={external ? 'Sylve Password Sign-In' : 'Password Sign-In'}
			help={external
				? 'Let them sign in to Sylve with their Sylve password.'
				: 'Let them sign in with their password. Off leaves SSH keys and passkeys.'}
			checked={passwordOn}
			disabled={saving}
			onChange={(value) => (passwordOn = value)}
		/>
		<Toggle
			id="{id}-locked"
			label="Locked"
			help={external
				? 'Signs them out of Sylve and blocks Sylve sign-in until unlocked.'
				: 'Signs them out and blocks every sign-in until unlocked.'}
			checked={locked}
			disabled={saving}
			blocked={self && !original?.locked ? 'You can’t lock the account you’re signed in with' : ''}
			onChange={(value) => (locked = value)}
		/>
		{#if showDoas}
			<Toggle
				id="{id}-doas"
				label="Run Commands as root"
				help="Adds them to doas.conf, so they can run commands as root with doas."
				checked={doasOn}
				disabled={saving}
				onChange={(value) => (doasOn = value)}
			/>
		{/if}
		<div class={showDoas ? '' : 'sm:col-span-2'}>
			<Toggle
				id="{id}-guard"
				label="Fat Finger Protection"
				help="Ask before stopping, shutting down or restarting a VM or jail."
				checked={guard}
				disabled={saving}
				onChange={(value) => (guard = value)}
			/>
		</div>
	</div>
	{#if problem('doas')}
		<p class="text-destructive -mt-2 text-xs">{problem('doas')}</p>
	{/if}
</EditDialog>
