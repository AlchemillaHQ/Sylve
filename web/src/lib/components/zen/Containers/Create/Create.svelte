<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import { getNextGuestID } from '$lib/api/cluster/cluster';
	import {
		getCatalog,
		getCatalogTemplate,
		newStack,
		renderCatalogApp
	} from '$lib/api/container/catalog';
	import { newContainer } from '$lib/api/container/container';
	import {
		getContainerImages,
		getContainerNetworks,
		getMountableDatasets,
		getUsedPorts
	} from '$lib/api/container/resources';
	import { getCPUInfoResult } from '$lib/api/info/cpu';
	import { getSimpleJails } from '$lib/api/jail/jail';
	import { getLifecycleTask } from '$lib/api/task/lifecycle';
	import { getSimpleVMs } from '$lib/api/vm/vm';
	import { getPoolsResult } from '$lib/api/zfs/pool';
	import { Button } from '$lib/components/ui/button/index.js';
	import * as Dialog from '$lib/components/ui/dialog/index.js';
	import { Input } from '$lib/components/ui/input/index.js';
	import { ScrollArea } from '$lib/components/ui/scroll-area/index.js';
	import * as Select from '$lib/components/ui/select/index.js';
	import { Textarea } from '$lib/components/ui/textarea/index.js';
	import { allowed, hostDetail, nodePath } from '$lib/stores/permissions.svelte';
	import type { CatalogApp, CatalogTemplate } from '$lib/types/container/catalog';
	import type { ContainerNetwork, UsedPort } from '$lib/types/container/container';
	import { isLifecycleTaskActive, type LifecycleTask } from '$lib/types/task/lifecycle';
	import { formatBytesBinary } from '$lib/utils/bytes';
	import { describeContainerError } from '$lib/utils/container/errors';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, onMount, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { toast } from 'svelte-sonner';
	import { typing } from '../../typing.svelte';
	import FieldBlock from '../../VMs/Create/Field.svelte';
	import Toggle from '../../VMs/Create/Toggle.svelte';
	import type { Item } from '../containers';
	import Advanced from '../Spec/Advanced.svelte';
	import Command from '../Spec/Command.svelte';
	import Environment from '../Spec/Environment.svelte';
	import Image from '../Spec/Image.svelte';
	import Network from '../Spec/Network.svelte';
	import Resources from '../Spec/Resources.svelte';
	import Storage from '../Spec/Storage.svelte';
	import AppSettings from './AppSettings.svelte';
	import Catalog from './Catalog.svelte';
	import { initialSettings, settingProblems, suggestionsOf, type Settings } from './catalog';
	import {
		createError,
		createRequest,
		draftOf,
		FIELD_STEP,
		hasStepProblems,
		initialDraft,
		MEMBER_STEPS,
		problems,
		RESTARTS,
		stackPlanOf,
		STEPS,
		uniqueName,
		whole,
		type Context,
		type Draft,
		type Field,
		type StackPlan,
		type Step
	} from './create';

	type Phase = 'pick' | 'app' | 'wizard' | 'stack' | 'member' | 'progress';

	let {
		hostname,
		containers,
		start,
		onClose,
		onCreated
	}: {
		hostname: string;
		containers: Item[];
		start?: { image: string; os: Draft['os']; pool: string; name: string };
		onClose: () => void;
		onCreated: () => void;
	} = $props();

	const id = $props.id();
	const lifetime = new AbortController();
	const host = untrack(() => hostname);
	const others = untrack(() => containers);
	const seed = untrack(() => start);
	const hostAdmin = allowed('Sys.Modify', nodePath(host));
	const stacks = new Set(others.map((container) => container.stack).filter(Boolean));

	let ready = $state(false);
	let pools = $state.raw<{ name: string; free: number }[]>([]);
	let networks = $state.raw<ContainerNetwork[]>([]);
	let datasets = $state.raw<string[]>([]);
	let usedPorts = $state.raw<UsedPort[]>([]);
	let images = $state.raw<string[]>([]);
	let guestIds = $state.raw<number[]>([]);
	let logicalCores = $state(0);
	let apps = $state.raw<CatalogApp[] | null>(null);
	let catalogFailure = $state('');

	let phase = $state<Phase>(seed ? 'wizard' : 'pick');
	let opening = $state('');
	let pickError = $state('');
	let search = $state('');
	let category = $state('');
	let template = $state.raw<CatalogTemplate | null>(null);
	let settings = $state<Settings>({ variant: '', values: {}, choices: {}, stack: '' });
	const settingsTouched = new SvelteSet<string>();
	let settingsAttempted = $state(false);
	let rendering = $state(false);
	let appError = $state('');

	let draft = $state<Draft>(
		seed
			? {
					...initialDraft(),
					image: seed.image,
					os: seed.os,
					pool: seed.pool,
					name: uniqueName(
						seed.name,
						new Set(others.map((container) => container.name.toLowerCase()))
					)
				}
			: initialDraft()
	);
	let step = $state<Step>('basics');
	const touched = new SvelteSet<Field>();
	let attempted = $state(false);
	let serverErrors = $state<Partial<Record<Field, { message: string; value: string }>>>({});

	let plan = $state<StackPlan | null>(null);
	let stackForm = $state({ ocId: '', pool: '', startAtBoot: false });
	let stackAttempted = $state(false);
	let editing = $state<number | null>(null);

	let saving = $state(false);
	let saveError = $state('');
	let saveDetail = $state('');
	let accepted = $state.raw<{
		taskId: number;
		ocId: number;
		name: string;
		back: Phase;
	} | null>(null);
	let task = $state.raw<LifecycleTask | null>(null);
	let taskFailure = $state('');

	let member = $derived(phase === 'member');
	let context = $derived<Context>({
		names: new Set(others.map((container) => container.name.toLowerCase())),
		ids: new Set([...others.map((container) => container.ocId), ...guestIds]),
		pools: pools.map((pool) => ({
			name: pool.name,
			free: pool.free,
			blocked: allowed('Datastore.AllocateSpace', `/storage/${pool.name}`)
				? ''
				: 'You can’t use space on this pool'
		})),
		networks,
		hostAdmin,
		logicalCores
	});
	let issues = $derived(problems(draft, context, member));
	let valid = $derived(Object.values(issues).every((issue) => !issue));
	let steps = $derived(member ? MEMBER_STEPS : STEPS);
	let index = $derived(steps.findIndex((entry) => entry.id === step));
	let last = $derived(index === steps.length - 1);
	let settingIssues = $derived(template ? settingProblems(template, settings) : {});
	let suggestions = $derived(suggestionsOf(template));
	let stackIssues = $derived.by(() => {
		const result: { ocId?: string; pool?: string } = {};
		if (!stackForm.ocId.trim()) result.ocId = 'Required';
		else if (whole(stackForm.ocId, 1, 9999) === null) result.ocId = 'A number from 1 to 9999';
		const pool = context.pools.find((entry) => entry.name === stackForm.pool);
		if (!stackForm.pool) result.pool = 'Required';
		else if (pool?.blocked) result.pool = pool.blocked;
		return result;
	});
	let memberIssues = $derived(
		(plan?.members ?? []).map((entry) =>
			Object.values(problems(draftOf(entry, initialDraft()), context, true)).some(Boolean)
		)
	);

	onMount(async () => {
		const signal = lifetime.signal;
		void loadCatalog();
		const [poolList, networkList, datasetList, ports, vms, jails, next, cpu] = await Promise.all([
			getPoolsResult(false, { hostname: host, signal }).catch(() => null),
			getContainerNetworks(host).catch(() => []),
			getMountableDatasets(host).catch(() => []),
			getUsedPorts(host).catch(() => []),
			getSimpleVMs(host, signal).catch(() => []),
			getSimpleJails(host, signal).catch(() => []),
			getNextGuestID().catch(() => 0),
			hostDetail(host, () => getCPUInfoResult({ hostname: host, signal }), null).catch(() => null)
		]);
		if (signal.aborted) return;
		pools = Array.isArray(poolList)
			? poolList.map((pool) => ({ name: pool.name, free: pool.free }))
			: [];
		networks = networkList;
		datasets = datasetList;
		usedPorts = ports;
		guestIds = [...vms.map((vm) => vm.rid), ...jails.map((jail) => jail.ctId)];
		logicalCores = cpu && !isAPIResponse(cpu) ? cpu.logicalCores : 0;
		draft.ocId = next > 0 ? String(next) : '';
		stackForm.ocId = draft.ocId;
		const usable = context.pools.filter((pool) => !pool.blocked);
		if (seed) {
			stackForm.pool = seed.pool;
			void loadImages(seed.pool);
		} else if (usable.length === 1) {
			draft.pool = usable[0].name;
			stackForm.pool = usable[0].name;
			void loadImages(usable[0].name);
		}
		ready = true;
	});

	const poll = setInterval(() => {
		if (accepted && (!task || isLifecycleTaskActive(task))) void followTask();
	}, 2000);
	onDestroy(() => {
		clearInterval(poll);
		lifetime.abort();
	});

	async function loadCatalog() {
		catalogFailure = '';
		apps = null;
		const [result] = await Promise.all([
			getCatalog(host).catch(() => null),
			new Promise((resolve) => setTimeout(resolve, 1500))
		]);
		if (lifetime.signal.aborted) return;
		if (!result || isAPIResponse(result)) {
			catalogFailure = result ? describeContainerError(result).title : 'It couldn’t be reached';
			apps = [];
			return;
		}
		apps = [...result].sort(
			(a, b) => Number(a.os === 'linux') - Number(b.os === 'linux') || a.name.localeCompare(b.name)
		);
	}

	async function loadImages(pool: string) {
		images = [];
		if (!pool) return;
		const list = await getContainerImages(pool, host).catch(() => []);
		if (lifetime.signal.aborted || draft.pool !== pool) return;
		images = [...new Set(list.flatMap((image) => image.names))].sort();
	}

	function resetForm(next: Draft) {
		draft = next;
		touched.clear();
		attempted = false;
		serverErrors = {};
		saveError = '';
		saveDetail = '';
	}

	function startCustom() {
		template = null;
		resetForm({ ...initialDraft(), ocId: draft.ocId, pool: draft.pool });
		step = 'basics';
		phase = 'wizard';
	}

	async function pickApp(app: CatalogApp) {
		if (opening) return;
		opening = `${app.source}/${app.id}`;
		pickError = '';
		try {
			const result = await getCatalogTemplate(app.source, app.id, host);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				pickError = `${app.name}: ${describeContainerError(result).title}`;
				return;
			}
			template = result;
			settings = initialSettings(result, stacks);
			settingsTouched.clear();
			settingsAttempted = false;
			appError = '';
			phase = 'app';
		} catch (error) {
			if (!lifetime.signal.aborted && !isRequestCancellation(error)) {
				pickError = `${app.name} couldn’t be loaded.`;
			}
		} finally {
			opening = '';
		}
	}

	function settingProblem(name: string): string {
		const issue = settingIssues[name] ?? '';
		if (typing(name === '__stack' ? `${id}-stack` : `${id}-var-${name}`)) return '';
		if (settingsAttempted) return issue;
		return settingsTouched.has(name) && issue !== 'Required' ? issue : '';
	}

	async function useApp() {
		if (!template || rendering) return;
		settingsAttempted = true;
		if (Object.keys(settingIssues).length) return;
		rendering = true;
		appError = '';
		try {
			const values = Object.fromEntries(
				Object.entries(settings.values).map(([name, value]) => [name, String(value ?? '')])
			);
			const result = await renderCatalogApp(
				template.app.source,
				template.app.id,
				{ ...$state.snapshot(settings), stack: settings.stack.trim(), values },
				host
			);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				const problem = describeContainerError(result);
				appError = problem.detail ? `${problem.title} (${problem.detail})` : problem.title;
				return;
			}
			if (result.stack) {
				plan = stackPlanOf(result);
				stackAttempted = false;
				saveError = '';
				saveDetail = '';
				phase = 'stack';
				return;
			}
			const rendered = result.containers[0];
			if (!rendered) {
				appError = 'The app has no containers to create.';
				return;
			}
			resetForm({
				...draftOf(rendered, { ...initialDraft(), ocId: draft.ocId, pool: draft.pool }),
				name: uniqueName(rendered.name, context.names)
			});
			step = 'basics';
			phase = 'wizard';
		} catch (error) {
			if (!lifetime.signal.aborted && !isRequestCancellation(error)) {
				appError = 'The app couldn’t be prepared.';
			}
		} finally {
			if (!lifetime.signal.aborted) rendering = false;
		}
	}

	function problem(field: Field): string {
		const server = serverErrors[field];
		if (server && server.value === JSON.stringify(draft[field])) return server.message;
		const issue = issues[field] ?? '';
		if (typing(`${id}-${field}`)) return '';
		if (attempted) return issue;
		return touched.has(field) && issue !== 'Required' ? issue : '';
	}

	function stackProblem(field: 'ocId' | 'pool'): string {
		const issue = stackIssues[field] ?? '';
		if (stackAttempted) return issue;
		if (field === 'pool' || issue === 'Required' || typing(`${id}-stack-id`)) return '';
		return issue;
	}

	function touch(field: Field) {
		touched.add(field);
	}

	function stepFlagged(target: Step): boolean {
		return (Object.keys(FIELD_STEP) as Field[]).some(
			(field) => FIELD_STEP[field] === target && Boolean(problem(field))
		);
	}

	function go(offset: number) {
		const next = steps[index + offset];
		if (next) step = next.id;
	}

	function back() {
		if (phase === 'app') phase = 'pick';
		else if (phase === 'stack') phase = 'app';
		else if (phase === 'member') phase = 'stack';
		else if (phase === 'wizard') {
			if (index > 0) go(-1);
			else phase = template ? 'app' : 'pick';
		}
	}

	function onSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (phase === 'app') void useApp();
		else if (phase === 'stack') void createStack();
		else if ((phase === 'wizard' || phase === 'member') && !last) go(1);
		else if (phase === 'member') saveMember();
		else if (phase === 'wizard') void create();
	}

	async function create() {
		attempted = true;
		if (saving || !ready) return;
		if (!valid) {
			const first = steps.find((entry) => hasStepProblems(entry.id, issues));
			if (first) step = first.id;
			return;
		}
		saving = true;
		saveError = '';
		saveDetail = '';
		const request = createRequest(draft);
		const name = request.title || request.name;
		try {
			const result = await newContainer(request, host);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				const detail = createError(result);
				if (detail.field) {
					serverErrors[detail.field] = {
						message: detail.message,
						value: JSON.stringify(draft[detail.field])
					};
					step = FIELD_STEP[detail.field];
				} else {
					saveError = detail.message;
					saveDetail = detail.detail;
				}
				return;
			}
			accepted = { taskId: result.taskId, ocId: result.ocId, name, back: 'wizard' };
			task = null;
			taskFailure = '';
			phase = 'progress';
			onCreated();
			void followTask();
		} catch (error) {
			if (!lifetime.signal.aborted && !isRequestCancellation(error)) {
				saveError = 'The container couldn’t be created.';
			}
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}

	function editMember(position: number) {
		if (!plan) return;
		const entry = plan.members[position];
		editing = position;
		resetForm(draftOf($state.snapshot(entry), initialDraft()));
		attempted = memberIssues[position] ?? false;
		step = 'image';
		phase = 'member';
	}

	function saveMember() {
		attempted = true;
		if (!plan || editing === null) return;
		if (!valid) {
			const first = steps.find((entry) => hasStepProblems(entry.id, issues));
			if (first) step = first.id;
			return;
		}
		const entry = plan.members[editing];
		const request = createRequest(draft);
		plan.members[editing] = {
			...request,
			ocId: 0,
			pool: '',
			name: entry.name,
			title: entry.title,
			network: entry.network,
			startAtBoot: false,
			startOrder: entry.startOrder
		};
		editing = null;
		phase = 'stack';
	}

	async function createStack() {
		stackAttempted = true;
		if (!plan || saving) return;
		if (Object.keys(stackIssues).length) return;
		const broken = memberIssues.findIndex(Boolean);
		if (broken >= 0) {
			saveError = `${plan.members[broken].title || plan.members[broken].name} needs attention first.`;
			saveDetail = '';
			return;
		}
		saving = true;
		saveError = '';
		saveDetail = '';
		const snapshot = $state.snapshot(plan);
		try {
			const result = await newStack(
				{
					stack: snapshot.stack,
					pool: stackForm.pool,
					ocId: Number(stackForm.ocId),
					startAtBoot: stackForm.startAtBoot,
					containers: snapshot.members
				},
				host
			);
			if (lifetime.signal.aborted) return;
			if (isAPIResponse(result)) {
				const detail = createError(result);
				saveError = detail.message;
				saveDetail = detail.detail;
				return;
			}
			const main = snapshot.members.find((entry) => entry.webPort > 0)?.name;
			accepted = {
				taskId: result.taskId,
				ocId: result.containers.find((entry) => entry.name === main)?.ocId ?? result.ocId,
				name: snapshot.title,
				back: 'stack'
			};
			task = null;
			taskFailure = '';
			phase = 'progress';
			onCreated();
			void followTask();
		} catch (error) {
			if (!lifetime.signal.aborted && !isRequestCancellation(error)) {
				saveError = 'The stack couldn’t be created.';
			}
		} finally {
			if (!lifetime.signal.aborted) saving = false;
		}
	}

	async function followTask() {
		if (!accepted) return;
		const result = await getLifecycleTask(accepted.taskId, host, lifetime.signal).catch(() => null);
		if (lifetime.signal.aborted || !result) return;
		if (isAPIResponse(result)) {
			taskFailure = 'Sylve couldn’t read the progress. It keeps going in the background.';
			return;
		}
		const before = task;
		task = result;
		taskFailure = '';
		if (before && isLifecycleTaskActive(before) && !isLifecycleTaskActive(result)) onCreated();
		if (result.status === 'success' && (!before || isLifecycleTaskActive(before))) {
			toast.success(`${accepted.name} created`, { position: 'bottom-center' });
		}
	}

	function backToSettings() {
		const target = accepted?.back ?? 'wizard';
		accepted = null;
		task = null;
		taskFailure = '';
		phase = target;
	}

	function closeDialog() {
		if (accepted && (!task || isLifecycleTaskActive(task))) {
			toast.info(`${accepted.name} keeps being created in the background`, {
				position: 'bottom-center'
			});
		}
		onClose();
	}

	function setPool(pool: string) {
		draft.pool = pool;
		touched.add('pool');
		void loadImages(pool);
	}

	function reviewNetwork(): string {
		if (draft.network === 'host') return 'Host Network';
		const label =
			draft.network === 'default'
				? 'Default'
				: (networks.find((network) => network.name === draft.network)?.name ?? draft.network);
		const ports = draft.ports
			.filter((port) => port.hostPort && port.containerPort)
			.map((port) => `${port.hostPort} → ${port.containerPort}`);
		return [label, draft.ip.trim(), ports.length ? `Ports ${ports.join(', ')}` : '']
			.filter(Boolean)
			.join(' · ');
	}

	let title = $derived(
		phase === 'member' && plan && editing !== null
			? `Edit ${plan.members[editing].title || plan.members[editing].name}`
			: phase === 'stack'
				? 'New Stack'
				: 'New Container'
	);
</script>

{#snippet text(
	field: Field,
	key: 'name' | 'title' | 'ocId',
	label: string,
	help: string,
	placeholder: string
)}
	<FieldBlock id="{id}-{field}" {label} {help} error={problem(field)}>
		<Input
			id="{id}-{field}"
			value={draft[key]}
			{placeholder}
			autocomplete="off"
			spellcheck={false}
			disabled={saving}
			oninput={(event) => (draft[key] = event.currentTarget.value)}
			onblur={() => touched.add(field)}
			aria-invalid={problem(field) ? true : undefined}
		/>
	</FieldBlock>
{/snippet}

{#snippet poolSelect(value: string, error: string, onChange: (value: string) => void, help: string)}
	<FieldBlock id="{id}-pool" label="Pool" {help} {error}>
		<Select.Root type="single" {value} onValueChange={onChange} disabled={saving}>
			<Select.Trigger
				id="{id}-pool"
				class="bg-background h-9 w-full dark:hover:bg-input/30"
				aria-invalid={error ? true : undefined}
			>
				<span class="truncate {value ? '' : 'text-muted-foreground'}">
					{value || 'Choose a Pool'}
				</span>
			</Select.Trigger>
			<Select.Content class="z-60">
				{#each context.pools as pool (pool.name)}
					<Select.Item value={pool.name} label={pool.name} disabled={Boolean(pool.blocked)}>
						{pool.name}
						<span class="text-muted-foreground ml-auto text-xs">
							{pool.blocked || `${formatBytesBinary(pool.free ?? 0, { fallback: '0 B' })} free`}
						</span>
					</Select.Item>
				{:else}
					<p class="text-muted-foreground px-2 py-1.5 text-sm">No pools on this node.</p>
				{/each}
			</Select.Content>
		</Select.Root>
	</FieldBlock>
{/snippet}

{#snippet basics()}
	<div class="grid gap-4 sm:grid-cols-[minmax(0,1fr)_10rem]">
		{@render text(
			'name',
			'name',
			'Name',
			'Letters, digits and hyphens. It’s also the container’s hostname and its name on its network.',
			'FreeBSD'
		)}
		{@render text(
			'ocId',
			'ocId',
			'ID',
			'A number from 1 to 9999. VMs, jails and containers share these IDs, and Sylve suggests the next free one.',
			'ID'
		)}
	</div>
	<div class="grid gap-4 sm:grid-cols-2">
		{@render text(
			'title',
			'title',
			'Display Name',
			'The name Sylve shows for it. Leave it empty to show its name.',
			'Optional'
		)}
		{@render poolSelect(
			draft.pool,
			problem('pool'),
			setPool,
			'Holds the container’s image and volumes.'
		)}
	</div>
	<FieldBlock id="{id}-description" label="Description">
		<Textarea
			id="{id}-description"
			value={draft.description}
			placeholder="Optional"
			rows={5}
			disabled={saving}
			oninput={(event) => (draft.description = event.currentTarget.value)}
		/>
	</FieldBlock>
{/snippet}

{#snippet fact(label: string, value: string, target: Step)}
	<div class="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-0.5">
		<dt class="text-muted-foreground flex items-center gap-1.5 text-xs">
			{label}
			{#if hasStepProblems(target, issues) && attempted}
				<span class="icon-[lucide--alert-circle] text-destructive size-3" aria-hidden="true"></span>
			{/if}
		</dt>
		<dd class="text-sm break-words">{value || '—'}</dd>
	</div>
{/snippet}

{#snippet review()}
	<dl class="grid gap-3 rounded-md border px-3 py-2.5 sm:grid-cols-2">
		{@render fact(
			'Name',
			[draft.title.trim() || draft.name.trim(), draft.ocId.trim()].filter(Boolean).join(' · '),
			'basics'
		)}
		{@render fact('Pool', draft.pool, 'basics')}
		{@render fact(
			'Image',
			[draft.image.trim(), draft.os ? (draft.os === 'linux' ? 'Linux' : 'FreeBSD') : '']
				.filter(Boolean)
				.join(' · '),
			'image'
		)}
		{@render fact(
			'Environment',
			draft.env.filter((entry) => entry.name.trim()).length
				? `${draft.env.filter((entry) => entry.name.trim()).length} set`
				: 'Image defaults',
			'image'
		)}
		{@render fact('Network', reviewNetwork(), 'network')}
		{@render fact(
			'Mounts',
			draft.mounts.length ? draft.mounts.map((mount) => mount.target || '—').join(', ') : 'None',
			'storage'
		)}
		{@render fact(
			'Resources',
			draft.limits && (draft.cores.trim() || draft.memory.trim())
				? [
						draft.cores.trim()
							? `${draft.cores} ${draft.cores.trim() === '1' ? 'core' : 'cores'}`
							: '',
						draft.memory.trim()
					]
						.filter(Boolean)
						.join(' · ')
				: 'No limits',
			'resources'
		)}
		{@render fact(
			'Start',
			[
				draft.startAfterCreate ? 'After creation' : '',
				draft.startAtBoot ? `At boot (order ${draft.startOrder || 0})` : ''
			]
				.filter(Boolean)
				.join(', ') || 'Manually',
			'resources'
		)}
		{@render fact(
			'Restart Policy',
			RESTARTS.find((option) => option.value === draft.restart)?.label ?? draft.restart,
			'resources'
		)}
		{#if template}
			{@render fact('App', template.app.name, 'basics')}
		{/if}
	</dl>
	{#if attempted && !valid}
		<p class="text-destructive text-sm" role="alert">Fix the steps marked in red first.</p>
	{/if}
{/snippet}

{#snippet stepBody()}
	{#if step === 'basics'}
		{@render basics()}
	{:else if step === 'image'}
		<Image {id} bind:draft {images} disabled={saving} {problem} {touch} />
		<Environment {id} bind:draft disabled={saving} {problem} {touch} />
	{:else if step === 'network'}
		<Network
			{id}
			bind:draft
			{networks}
			{usedPorts}
			{hostAdmin}
			fixed={member ? (plan?.stack ?? '') : ''}
			disabled={saving}
			{problem}
			{touch}
		/>
	{:else if step === 'storage'}
		<Storage
			{id}
			bind:draft
			{datasets}
			suggestions={member ? [] : suggestions}
			app={template?.app.name ?? ''}
			{hostAdmin}
			disabled={saving}
			{problem}
			{touch}
		/>
	{:else if step === 'resources'}
		<Resources {id} bind:draft {member} {logicalCores} disabled={saving} {problem} {touch} />
	{:else if step === 'advanced'}
		<Command {id} bind:draft disabled={saving} {problem} {touch} />
		<Advanced {id} bind:draft {hostAdmin} disabled={saving} {problem} {touch} />
	{:else}
		{@render review()}
	{/if}
{/snippet}

{#snippet stackBody()}
	{#if plan}
		<div class="grid gap-4 sm:grid-cols-[10rem_minmax(0,1fr)]">
			<FieldBlock
				id="{id}-stack-id"
				label="First ID"
				help="The containers take free IDs from this one on."
				error={stackProblem('ocId')}
			>
				<Input
					id="{id}-stack-id"
					value={stackForm.ocId}
					placeholder="ID"
					inputmode="numeric"
					autocomplete="off"
					disabled={saving}
					oninput={(event) => (stackForm.ocId = event.currentTarget.value)}
					aria-invalid={stackProblem('ocId') ? true : undefined}
				/>
			</FieldBlock>
			{@render poolSelect(
				stackForm.pool,
				stackProblem('pool'),
				(value) => (stackForm.pool = value),
				'Holds the containers’ images, volumes and the stack’s folders.'
			)}
		</div>
		<Toggle
			id="{id}-stack-boot"
			label="Start at Boot"
			help="Start the stack’s containers when the node starts."
			checked={stackForm.startAtBoot}
			disabled={saving}
			onChange={(value) => (stackForm.startAtBoot = value)}
		/>
		<FieldBlock
			id="{id}-stack-members"
			label="Containers"
			help="They share a network of their own named {plan.stack}, and reach each other by name. Edit one to change its image, environment, ports, storage or limits before the stack is created."
			labelFor={false}
		>
			<ul class="divide-y rounded-md border">
				{#each plan.members as entry, position (entry.name)}
					<li class="flex min-w-0 items-center justify-between gap-3 px-3 py-2">
						<div class="grid min-w-0 grid-cols-[minmax(0,1fr)]">
							<span class="flex min-w-0 items-baseline gap-1.5">
								<span class="truncate text-sm font-medium">{entry.title || entry.name}</span>
								{#if entry.title}
									<span class="text-muted-foreground truncate font-mono text-xs">{entry.name}</span>
								{/if}
							</span>
							<span class="text-muted-foreground truncate font-mono text-xs" title={entry.image}>
								{entry.image}{entry.ports.length
									? ` · ${entry.ports.map((port) => `${port.hostPort} → ${port.containerPort}`).join(', ')}`
									: ''}
							</span>
							{#if memberIssues[position]}
								<span class="text-destructive text-xs">(Needs attention)</span>
							{/if}
						</div>
						<Button
							type="button"
							variant="outline"
							size="sm"
							class="h-8 shrink-0"
							disabled={saving}
							onclick={() => editMember(position)}
						>
							Edit
						</Button>
					</li>
				{/each}
			</ul>
		</FieldBlock>
	{/if}
{/snippet}

{#snippet progressView()}
	{@const failed = task?.status === 'failed'}
	{@const done = task?.status === 'success'}
	<div class="space-y-4 p-4">
		<p class="flex items-start gap-2.5 text-sm">
			{#if done}
				<span
					class="icon-[lucide--circle-check] mt-0.5 size-4 shrink-0 text-emerald-600"
					aria-hidden="true"
				></span>
				<span><span class="font-medium">{accepted?.name}</span> is ready.</span>
			{:else if failed}
				<span
					class="icon-[lucide--circle-x] text-destructive mt-0.5 size-4 shrink-0"
					aria-hidden="true"
				></span>
				<span><span class="font-medium">{accepted?.name}</span> couldn’t be created.</span>
			{:else}
				<span
					class="icon-[lucide--loader-circle] mt-0.5 size-4 shrink-0 animate-spin"
					aria-hidden="true"
				></span>
				<span>
					Creating <span class="font-medium">{accepted?.name}</span>. You can close this; it keeps
					going in the background.
				</span>
			{/if}
		</p>
		{#if !done && !failed}
			<p
				class="text-muted-foreground bg-muted/40 rounded-md border px-3 py-2 text-xs break-words"
				role="status"
			>
				{task?.message && task.message !== task.status ? task.message : 'Getting started…'}
			</p>
		{/if}
		{#if failed}
			{@const problem = createError(task?.error ?? '')}
			<div
				class="space-y-2 rounded-md border border-red-500/30 bg-red-500/5 px-3 py-2.5"
				role="alert"
			>
				<p class="text-destructive text-sm font-medium">{problem.message}</p>
				{#if problem.detail}
					<p class="text-sm break-words">{problem.detail}</p>
				{/if}
				{#if task?.error}
					<details class="text-muted-foreground text-xs">
						<summary class="cursor-pointer select-none">Technical Details</summary>
						<p class="mt-1 font-mono break-all">{task.error}</p>
					</details>
				{/if}
			</div>
		{/if}
		{#if taskFailure}
			<p class="text-muted-foreground text-xs" role="status">{taskFailure}</p>
		{/if}
	</div>
{/snippet}

<Dialog.Root
	open
	onOpenChange={(open) => {
		if (!open && !saving) closeDialog();
	}}
>
	<Dialog.Content
		class="flex flex-col gap-0 overflow-hidden p-0 {phase === 'progress'
			? 'max-h-[calc(100dvh-2rem)] sm:max-w-lg'
			: 'h-[min(46rem,calc(100dvh-2rem))] sm:max-w-4xl'}"
		showCloseButton={false}
		escapeKeydownBehavior={saving ? 'ignore' : 'close'}
		interactOutsideBehavior="ignore"
		aria-busy={saving || rendering}
	>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={onSubmit} novalidate>
			<div class="flex shrink-0 items-center justify-between gap-3 border-b px-4 pt-4 pb-3">
				<Dialog.Header class="min-w-0 text-left">
					<Dialog.Title class="flex min-h-9 items-center gap-2.5 text-base leading-snug">
						<span
							class="{phase === 'stack'
								? 'icon-[lucide--layers]'
								: 'icon-[lucide--container]'} text-zen-highlight-foreground size-5 shrink-0"
							aria-hidden="true"
						></span>
						<span class="min-w-0 truncate">{title}</span>
						{#if template && phase !== 'pick' && phase !== 'progress'}
							<span class="text-muted-foreground min-w-0 truncate text-sm font-normal">
								· {template.app.name}
							</span>
						{/if}
					</Dialog.Title>
					<Dialog.Description class="sr-only">Create a container on {host}.</Dialog.Description>
				</Dialog.Header>
				<Dialog.Close disabled={saving}>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="icon"
							class="size-9 shrink-0"
							disabled={saving}
						>
							<span class="icon-[lucide--x] size-5" aria-hidden="true"></span>
							<span class="sr-only">Close</span>
						</Button>
					{/snippet}
				</Dialog.Close>
			</div>

			{#if phase === 'progress'}
				<ScrollArea
					class="flex min-h-0 flex-1 flex-col"
					fade
					scrollbarYClasses="hidden"
					viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
				>
					{@render progressView()}
				</ScrollArea>
				<div class="flex shrink-0 items-center justify-end gap-2 border-t p-4">
					{#if task?.status === 'failed'}
						<Button type="button" variant="outline" class="h-9" onclick={backToSettings}>
							Back to Settings
						</Button>
					{/if}
					{#if task?.status === 'success' && accepted}
						<Button type="button" variant="outline" class="h-9" onclick={closeDialog}>Close</Button>
						<Button
							type="button"
							class="h-9"
							href="/{host}/container/{accepted.ocId}/summary"
							onclick={() => onClose()}
						>
							Open Container
						</Button>
					{:else}
						<Button type="button" class="h-9" onclick={closeDialog}>Close</Button>
					{/if}
				</div>
			{:else if phase === 'wizard' || phase === 'member'}
				<div class="flex min-h-0 flex-1 flex-col md:flex-row">
					<nav
						class="flex shrink-0 gap-1 overflow-x-auto border-b p-2 md:w-52 md:flex-col md:overflow-visible md:border-r md:border-b-0"
						aria-label="Steps"
					>
						{#each steps as entry, position (entry.id)}
							{@const flagged = stepFlagged(entry.id)}
							<button
								type="button"
								class="focus-visible:ring-ring flex shrink-0 items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-sm focus-visible:ring-2 focus-visible:outline-none {entry.id ===
								step
									? 'bg-muted text-foreground font-medium'
									: 'text-muted-foreground hover:bg-muted/50 hover:text-foreground'}"
								aria-current={entry.id === step ? 'step' : undefined}
								onclick={() => (step = entry.id)}
							>
								<span
									class="flex size-6 shrink-0 items-center justify-center rounded-full border text-xs tabular-nums {flagged
										? 'border-destructive text-destructive'
										: entry.id === step
											? 'border-primary text-primary'
											: ''}"
									aria-hidden="true"
								>
									{#if flagged}
										<span class="icon-[lucide--alert-circle] size-3.5"></span>
									{:else}
										{position + 1}
									{/if}
								</span>
								<span class="truncate">{entry.label}</span>
								{#if flagged}
									<span class="sr-only">(needs attention)</span>
								{/if}
							</button>
						{/each}
					</nav>
					<ScrollArea
						class="flex min-h-0 flex-1 flex-col"
						fade
						scrollbarYClasses="hidden"
						viewportProps={{
							class: 'min-h-0 flex-1 overscroll-contain',
							role: 'region',
							'aria-label': steps[index]?.label ?? 'Container settings',
							tabindex: 0
						}}
					>
						{#if !ready}
							<div
								class="text-muted-foreground flex h-64 items-center justify-center gap-2 text-sm"
								role="status"
							>
								<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
								></span>
								Loading this node’s settings…
							</div>
						{:else}
							<div class="space-y-4 p-4">{@render stepBody()}</div>
						{/if}
					</ScrollArea>
				</div>
			{:else}
				<ScrollArea
					class="flex min-h-0 flex-1 flex-col"
					fade
					scrollbarYClasses="hidden"
					viewportProps={{ class: 'min-h-0 flex-1 overscroll-contain' }}
				>
					<div class="space-y-4 p-4">
						{#if phase === 'pick'}
							{#if pickError}
								<p class="text-destructive text-sm break-words" role="alert">{pickError}</p>
							{/if}
							<Catalog
								{id}
								hostname={host}
								{apps}
								failure={catalogFailure}
								{opening}
								bind:query={search}
								bind:category
								onPick={(app) => void pickApp(app)}
								onCustom={startCustom}
								onRetry={() => void loadCatalog()}
							/>
						{:else if phase === 'app' && template}
							<AppSettings
								{id}
								hostname={host}
								{template}
								bind:settings
								{datasets}
								{usedPorts}
								disabled={rendering}
								problem={settingProblem}
								touch={(name) => settingsTouched.add(name)}
							/>
						{:else if phase === 'stack'}
							{@render stackBody()}
						{/if}
					</div>
				</ScrollArea>
			{/if}

			{#if phase !== 'progress' && phase !== 'pick'}
				{#if appError && phase === 'app'}
					<p class="text-destructive shrink-0 border-t px-4 py-3 text-sm break-words" role="alert">
						{appError}
					</p>
				{/if}
				{#if saveError && phase !== 'app'}
					<div class="shrink-0 space-y-1 border-t px-4 py-3" role="alert">
						<p class="text-destructive text-sm break-words">{saveError}</p>
						{#if saveDetail}
							<p class="text-muted-foreground text-xs break-words">{saveDetail}</p>
						{/if}
					</div>
				{/if}
				<div class="flex shrink-0 items-center justify-between gap-3 border-t p-4">
					<Button
						type="button"
						variant="outline"
						class="h-9"
						disabled={saving || rendering}
						onclick={back}
					>
						{phase === 'member' ? 'Cancel' : 'Back'}
					</Button>
					<div class="flex items-center gap-2">
						{#if phase === 'app'}
							<Button
								type="submit"
								class="h-9 gap-2"
								disabled={rendering || (settingsAttempted && Object.keys(settingIssues).length > 0)}
							>
								{#if rendering}
									<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
									></span>
									Preparing…
								{:else}
									Next
								{/if}
							</Button>
						{:else if phase === 'stack'}
							<Button
								type="submit"
								class="h-9 gap-2"
								disabled={saving ||
									!ready ||
									(stackAttempted && Object.keys(stackIssues).length > 0)}
							>
								{#if saving}
									<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
									></span>
									Creating…
								{:else}
									Create Stack
								{/if}
							</Button>
						{:else}
							{#if !last}
								<Button type="submit" variant="outline" class="h-9" disabled={saving}>Next</Button>
							{/if}
							{#if phase === 'member'}
								<Button
									type="button"
									class="h-9"
									disabled={attempted && !valid}
									onclick={saveMember}
								>
									Save Container
								</Button>
							{:else}
								<Button
									type="button"
									class="h-9 gap-2"
									disabled={saving || !ready || (attempted && !valid)}
									onclick={() => void create()}
								>
									{#if saving}
										<span
											class="icon-[lucide--loader-circle] size-4 animate-spin"
											aria-hidden="true"
										></span>
										Creating…
									{:else}
										Create Container
									{/if}
								</Button>
							{/if}
						{/if}
					</div>
				</div>
			{/if}
		</form>
	</Dialog.Content>
</Dialog.Root>
