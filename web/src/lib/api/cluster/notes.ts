import { APIResponseSchema, type APIResponse } from '$lib/types/common';
import { NoteSchema, type Note } from '$lib/types/info/notes';
import { apiRequest, type NodeAPIRequestOptions } from '$lib/utils/http';
import { z } from 'zod/v4';

export async function getNotes(
	options?: Omit<NodeAPIRequestOptions, 'hostname'>
): Promise<Note[] | APIResponse> {
	return await apiRequest('/cluster/notes', z.array(NoteSchema), 'GET', undefined, options);
}

export async function createNote(title: string, content: string): Promise<APIResponse> {
	return await apiRequest('/cluster/notes', APIResponseSchema, 'POST', {
		title,
		content
	});
}

export async function editNote(id: number, title: string, content: string): Promise<APIResponse> {
	return await apiRequest(`/cluster/notes/${id}`, APIResponseSchema, 'PUT', {
		title,
		content
	});
}

export async function deleteNote(id: number): Promise<APIResponse> {
	return await apiRequest(`/cluster/notes/${id}`, APIResponseSchema, 'DELETE');
}

export async function deleteNotes(ids: number[]): Promise<APIResponse> {
	return await apiRequest(`/cluster/notes/bulk-delete`, APIResponseSchema, 'POST', {
		ids
	});
}
