import { Pool } from "pg";

/** The one connection pool for the service. */
export const db = new Pool({ connectionString: process.env.DATABASE_URL });
