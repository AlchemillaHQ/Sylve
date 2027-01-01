<script lang="ts">
	import { getJWTClaims } from '$lib/api/auth';
	import { deleteUser, editUser, listUsers } from '$lib/api/auth/local';
	import LocalUserForm from '$lib/components/custom/Authentication/LocalUserForm.svelte';
	import Passkeys from '$lib/components/custom/Authentication/Passkeys.svelte';
	import TwoFactor from '$lib/components/custom/Authentication/TwoFactor.svelte';
	import { storage } from '$lib';
	import { isDemoMode } from '$lib/demo/runtime';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import SpanWithIcon from '$lib/components/custom/SpanWithIcon.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import { userError } from '$lib/components/zen/Datacenter/Permissions/access.svelte';
	import { allowed, isSuperuser, permissions } from '$lib/stores/permissions.svelte';
	import type { User } from '$lib/types/auth';
	import type { APIResponse } from '$lib/types/common';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import { handleAPIError, isAPIResponse } from '$lib/utils/http';
	import { escapeHTML } from '$lib/utils/string';
	import { renderBadge } from '$lib/utils/table';
	import { convertDbTime, getLastUsage } from '$lib/utils/time';
	import { useInterval, watch } from 'runed';
	import { onMount, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import type { CellComponent } from 'tabulator-tables';

	let {
		data
	}: {
		data: {
			node: string;
			users: User[];
			realmLabels: Record<string, string>;
			loadErrors: APIResponse[];
		};
	} = $props();
	let users = $state(untrack(() => data.users));

	onMount(() => {
		for (const loadError of data.loadErrors) handleAPIError(loadError);
	});

	let reload = $state(false);
	let deleting = $state(false);
	const claims = getJWTClaims();

	function isSelf(user: User): boolean {
		const authType = claims?.custom_claims.authType;
		return (
			user.username === claims?.custom_claims.username &&
			user.source === (authType === 'sylve' ? 'local' : authType)
		);
	}

	function ownTwoFactor(user: User): boolean {
		return (
			!isDemoMode &&
			user.source !== 'oidc' &&
			isSelf(user) &&
			(user.shared || data.node === storage.localHostname)
		);
	}

	async function refreshUsers() {
		const [local, realm] = await Promise.all([
			listUsers('local', { hostname: data.node }),
			listUsers('oidc', { hostname: data.node })
		]);
		if (isAPIResponse(local) || isAPIResponse(realm)) {
			handleAPIError(isAPIResponse(local) ? local : (realm as APIResponse));
			return;
		}
		users = [...local, ...realm];
	}

	watch(
		() => reload,
		(value) => {
			if (!value) return;
			reload = false;
			void refreshUsers();
		}
	);

	useInterval(() => (storage.idle ? 120_000 : 30_000), {
		callback: () => {
			if (!storage.visible) return;
			void Promise.all([
				listUsers('local', { hostname: data.node }),
				listUsers('oidc', { hostname: data.node })
			]).then(([local, realm]) => {
				if (!isAPIResponse(local) && !isAPIResponse(realm)) users = [...local, ...realm];
			});
		}
	});

	let canModify = $derived(allowed('User.Modify', '/access'));
	let clustered = $derived(Object.keys(permissions.data?.nodes ?? {}).length > 1);

	function isAdminAccount(user: User): boolean {
		return user.source === 'local' && user.username === 'admin';
	}

	function changeBlock(user: User): string {
		if (!canModify) return 'You don’t have permission to change users';
		if (isAdminAccount(user) && !isSuperuser()) return 'Only a superuser can change admin';
		return '';
	}

	function lockBlock(user: User): string {
		if (!user.locked && isSelf(user)) return 'You can’t lock the account you’re signed in with';
		return changeBlock(user);
	}

	function deleteBlock(user: User): string {
		if (isAdminAccount(user)) return 'Each node needs its admin account';
		if (isSelf(user)) return 'You can’t delete the account you’re signed in with';
		return changeBlock(user);
	}

	async function toggleLock(user: User) {
		const result = await editUser(
			user.id,
			{
				username: user.username,
				fullName: user.fullName,
				email: user.email,
				locked: !user.locked,
				confirmGuestActions: user.confirmGuestActions
			},
			{ hostname: data.node }
		);
		if (isAPIResponse(result)) {
			handleAPIError(result);
			toast.error(userError(result, 'Failed to update user'), { position: 'bottom-center' });
			return;
		}
		reload = true;
	}

	function scope(user: User): string {
		if (user.shared || user.source === 'oidc') return 'All Nodes';
		return user.nameTaken
			? `Only on ${data.node} (name taken, can’t sign in)`
			: `Only on ${data.node}`;
	}

	function realmLabel(user: User): string {
		if (user.source !== 'oidc') return '';
		const realm = user.username.slice(user.username.lastIndexOf('@') + 1);
		return data.realmLabels[realm] ?? realm;
	}

	let tableData = $derived.by((): { rows: Row[]; columns: Column[] } => {
		const columns: Column[] = [
			{ field: 'id', title: 'ID', visible: false },
			{
				field: 'name',
				title: 'Name',
				formatter: (cell: CellComponent) => {
					const { realm, locked, twoFactor } = cell.getRow().getData();
					const badges = [
						realm ? renderBadge(realm, 'text-sky-400 border-sky-400/50') : '',
						twoFactor ? renderBadge('2FA', 'text-green-400 border-green-400/50') : '',
						locked ? renderBadge('Locked', 'uppercase text-red-400 border-red-400/50') : ''
					].join('');
					return `<span class="inline-flex items-baseline gap-1.5"><span>${escapeHTML(cell.getValue())}</span><span class="inline-flex translate-y-px gap-1.5">${badges}</span></span>`;
				}
			},
			{ field: 'scope', title: 'Available On', visible: clustered },
			{
				field: 'email',
				title: 'Email',
				// A realm user's email comes from their provider, so it's escaped like any remote text.
				formatter: (cell: CellComponent) => escapeHTML(cell.getValue() || '-')
			},
			{
				field: 'lastUsage',
				title: 'Last Sign-In',
				formatter: (cell: CellComponent) => getLastUsage(cell.getValue())
			},
			{ field: 'createdAt', title: 'Created At' }
		];
		const rows: Row[] = users.map((user) => ({
			id: user.id,
			name: user.username,
			scope: scope(user),
			realm: realmLabel(user),
			locked: user.locked,
			twoFactor: user.twoFactorEnabled,
			email: user.email,
			lastUsage: user.lastLoginTime ? convertDbTime(user.lastLoginTime) : 'Never',
			createdAt: user.createdAt ? convertDbTime(user.createdAt) : 'Never'
		}));
		return { rows, columns };
	});

	let query = $state('');
	let activeRows: Row[] | null = $state(null);
	let activeUser = $derived(users.find((user) => user.id === activeRows?.[0]?.id));

	let modals = $state({
		create: { open: false },
		delete: { open: false },
		edit: { open: false },
		passkeys: { open: false },
		twoFactor: { open: false },
		ownTwoFactor: { open: false }
	});
</script>

<svelte:head><title>Users · Data Center</title></svelte:head>

<div class="flex h-full flex-col overflow-hidden">
	<div class="flex h-10 w-full items-center gap-2 border-b p-2">
		<Search bind:query />

		<Button
			onclick={() => (modals.create.open = true)}
			size="sm"
			class="h-6 pointer-events-auto!"
			disabled={!canModify}
			title={canModify ? '' : 'You don’t have permission to change users'}
		>
			<SpanWithIcon icon="icon-[gg--add]" size="h-4 w-4" gap="gap-2" title="New" />
		</Button>

		{#if activeUser}
			{@const editBlock = changeBlock(activeUser)}
			{@const removeBlock = deleteBlock(activeUser)}
			{@const ownKeys = isSelf(activeUser)}
			<Button
				onclick={() => (modals.edit.open = true)}
				size="sm"
				variant="outline"
				class="h-6.5 pointer-events-auto!"
				disabled={Boolean(editBlock)}
				title={editBlock}
			>
				<SpanWithIcon icon="icon-[mdi--pencil]" size="h-4 w-4" gap="gap-2" title="Edit" />
			</Button>
			{#if !isAdminAccount(activeUser)}
				{@const lockReason = lockBlock(activeUser)}
				<Button
					onclick={() => activeUser && toggleLock(activeUser)}
					size="sm"
					variant="outline"
					class="h-6.5 pointer-events-auto!"
					disabled={Boolean(lockReason)}
					title={lockReason}
				>
					<SpanWithIcon
						icon={activeUser.locked ? 'icon-[mdi--lock-open]' : 'icon-[mdi--lock]'}
						size="h-4 w-4"
						gap="gap-2"
						title={activeUser.locked ? 'Unlock' : 'Lock'}
					/>
				</Button>
			{/if}
			<Button
				onclick={() => (modals.delete.open = true)}
				size="sm"
				variant="outline"
				class="h-6.5 pointer-events-auto!"
				disabled={deleting || Boolean(removeBlock)}
				title={removeBlock}
			>
				<SpanWithIcon icon="icon-[mdi--delete]" size="h-4 w-4" gap="gap-2" title="Delete" />
			</Button>
			{#if activeUser.source !== 'oidc'}
				<Button
					onclick={() => (modals.passkeys.open = true)}
					size="sm"
					variant="outline"
					class="h-6.5 pointer-events-auto!"
					disabled={!ownKeys && Boolean(editBlock)}
					title={!ownKeys && editBlock
						? editBlock
						: activeUser.passkeyEligible
							? 'Passkeys'
							: 'View existing passkeys; adding is unavailable for this user'}
				>
					<SpanWithIcon
						icon="icon-[mdi--fingerprint]"
						size="h-4 w-4"
						gap="gap-2"
						title="Passkeys"
					/>
				</Button>
			{/if}
			{#if ownTwoFactor(activeUser)}
				<Button
					onclick={() => (modals.ownTwoFactor.open = true)}
					size="sm"
					variant="outline"
					class="h-6.5"
				>
					<SpanWithIcon icon="icon-[mdi--shield-key]" size="h-4 w-4" gap="gap-2" title="2FA" />
				</Button>
			{:else if activeUser.source !== 'oidc' && !isSelf(activeUser)}
				<Button
					onclick={() => (modals.twoFactor.open = true)}
					size="sm"
					variant="outline"
					class="h-6.5 pointer-events-auto!"
					disabled={Boolean(editBlock)}
					title={editBlock}
				>
					<SpanWithIcon icon="icon-[mdi--shield-key]" size="h-4 w-4" gap="gap-2" title="2FA" />
				</Button>
			{/if}
		{/if}
	</div>

	{#key clustered}
		<TreeTable
			data={tableData}
			name="tt-permission-users"
			bind:parentActiveRow={activeRows}
			multipleSelect={false}
			bind:query
			dataTree={false}
		/>
	{/key}
</div>

{#if modals.create.open}
	<LocalUserForm bind:open={modals.create.open} {users} hostname={data.node} bind:reload />
{/if}

{#if modals.edit.open && activeUser}
	<LocalUserForm
		bind:open={modals.edit.open}
		{users}
		edit={true}
		user={activeUser}
		hostname={data.node}
		bind:reload
	/>
{/if}

{#if modals.ownTwoFactor.open}
	<TwoFactor
		onClose={() => {
			modals.ownTwoFactor.open = false;
			reload = true;
		}}
	/>
{/if}

{#if modals.passkeys.open && activeUser}
	<Passkeys
		bind:open={modals.passkeys.open}
		userId={activeUser.id}
		username={activeUser.username}
		hostname={data.node}
		registrationEligible={activeUser.passkeyEligible}
		bind:reload
	/>
{/if}

<AlertDialog
	bind:open={modals.delete.open}
	loading={deleting}
	loadingLabel="Deleting..."
	keepOpenOnConfirm={true}
	names={{ parent: 'User', element: activeUser?.username ?? '' }}
	actions={{
		onConfirm: async () => {
			if (deleting || !activeUser) return;
			deleting = true;
			try {
				const response = await deleteUser(activeUser.id, false, { hostname: data.node });
				if (isAPIResponse(response)) {
					handleAPIError(response);
					toast.error(userError(response, 'Failed to delete user'), { position: 'bottom-center' });
					return;
				}
				reload = true;
				activeRows = null;
				modals.delete.open = false;
				toast.success('User deleted', { position: 'bottom-center' });
			} finally {
				deleting = false;
			}
		},
		onCancel: () => (modals.delete.open = false)
	}}
>
	{#if activeUser?.nameTaken}
		<p class="text-muted-foreground text-sm">
			Grants for {activeUser.username}@sylve belong to the cluster-wide account with the same name,
			so they’re kept. That account can then sign in on {data.node}.
		</p>
	{/if}
</AlertDialog>

{#if modals.twoFactor.open && activeUser}
	<TwoFactor
		target={{ id: activeUser.id, name: activeUser.username, node: data.node }}
		onClose={() => {
			modals.twoFactor.open = false;
			reload = true;
		}}
	/>
{/if}
