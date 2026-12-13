// Al pedir el login se recuerda la vista para volver a ella después.
export function urlLogin(ruta: string): string {
	return `/login?volver=${encodeURIComponent(ruta)}`;
}

// Solo rutas propias: "//x" y "/\x" el navegador las toma como otro dominio (redirección abierta).
export function destinoTrasLogin(volver: string | null): string {
	if (!volver || !volver.startsWith('/') || volver.startsWith('//') || volver.startsWith('/\\')) return '/';
	if (volver === '/login' || volver.startsWith('/login?') || volver.startsWith('/login/')) return '/';
	return volver;
}
