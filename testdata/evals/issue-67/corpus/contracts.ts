import type { Server } from 'node:http';
import type { PoolClient } from 'pg';
import type React from 'react';

export interface Player<View> {
  token: string;
  name: string;
  slot: number | null;
  send: ((m: View) => void) | null;
  away: boolean;
  awayTimer?: ReturnType<typeof setTimeout>;
}

export interface UserRepository {
  findById(id: string): Promise<Record<string, unknown> | null>;
  withRawClient(fn: (client: PoolClient) => Promise<void>): Promise<void>;
  buildSelectSql(table: string): string;
}

export interface QuackstormControls {
  phase: 'choice' | 'playing' | 'won';
  stars: number;
  level: number;
  narrator: string;
  canvasRef: React.RefObject<HTMLCanvasElement | null>;
  onPointerDown: (e: React.PointerEvent) => void;
  onPointerMove: (e: React.PointerEvent) => void;
  onPointerUp: (e: React.PointerEvent) => void;
  choose: (index: 0 | 1) => void;
  replay: () => void;
}

export interface GameServerOptions {
  port?: number;
  server?: Server;
  idleMs?: number;
}

export interface QuackstormState {
  seed: number;
  level: number;
  phase: 'choice' | 'playing' | 'won';
  keepHp: number;
  keepMaxHp: number;
  bread: number;
  stepCount: number;
  nextId: number;
}
