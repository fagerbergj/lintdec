interface OrderRow {
  id: string;
  userId: string;
  status: string;
  balance: number;
}

export async function loadCustomerSummaries(prisma: any, customerIds: string[]) {
  const results = [];
  for (const id of customerIds) {
    const customer = await prisma.customer.findUnique({ where: { id } });
    const orders = await prisma.order.findMany({ where: { customerId: id } });
    results.push({ customer, count: orders.length });
  }
  return results;
}

export async function loadCustomerSummariesBatched(prisma: any, customerIds: string[]) {
  const customers = await prisma.customer.findMany({ where: { id: { in: customerIds } } });
  const orders = await prisma.order.findMany({ where: { customerId: { in: customerIds } } });
  const byCustomer = new Map<string, number>();
  for (const o of orders) {
    byCustomer.set(o.customerId, (byCustomer.get(o.customerId) ?? 0) + 1);
  }
  return customers.map((c: any) => ({ customer: c, count: byCustomer.get(c.id) ?? 0 }));
}

export async function insertChunks(db: any, rows: OrderRow[]) {
  const chunkSize = 250;
  for (let i = 0; i < rows.length; i += chunkSize) {
    const batch = rows.slice(i, i + chunkSize);
    await db.insertInto('orders').values(batch).execute();
  }
}

export async function chargeOrder(db: any, stripe: any, mailer: any, orderId: string, amountCents: number) {
  return db.transaction(async (tx: any) => {
    await tx.updateTable('orders').set({ status: 'charging' }).where('id', '=', orderId).execute();
    const charge = await stripe.charges.create({ amount: amountCents, currency: 'usd' });
    await mailer.sendMail({ to: 'billing@example.com', subject: `Charged ${charge.id}` });
    await tx.updateTable('orders').set({ status: 'paid', chargeId: charge.id }).where('id', '=', orderId).execute();
    return charge.id;
  });
}

export async function chargeOrderOutbox(db: any, orderId: string, amountCents: number) {
  const record = await db.transaction(async (tx: any) => {
    await tx.updateTable('orders').set({ status: 'pending_charge' }).where('id', '=', orderId).execute();
    await tx.insertInto('outbox_events').values({ kind: 'charge_order', orderId, amountCents }).execute();
    return { orderId, amountCents };
  });
  return record;
}

export async function notifyAfterCommit(db: any, mailer: any, orderId: string) {
  await db.transaction(async (tx: any) => {
    await tx.updateTable('orders').set({ status: 'confirmed' }).where('id', '=', orderId).execute();
  });
  await mailer.sendMail({ to: 'customer@example.com', subject: `Order ${orderId} confirmed` });
}

export async function createOrderWithAudit(prisma: any, order: OrderRow, items: { sku: string; qty: number }[]) {
  return prisma.$transaction(async (tx: any) => {
    await tx.order.create({ data: order });
    await prisma.inventory.update({ where: { sku: items[0].sku }, data: { reserved: { increment: 1 } } });
    return order.id;
  });
}

export async function importLineItems(db: any, orderId: string, items: { sku: string; qty: number }[]) {
  await db.transaction(async (tx: any) => {
    items.forEach(async (item) => {
      await tx.insertInto('order_items').values({ orderId, sku: item.sku, qty: item.qty }).execute();
    });
  });
}

export async function createOrderClean(prisma: any, order: OrderRow, items: { sku: string; qty: number }[]) {
  const existing = await prisma.order.findUnique({ where: { id: order.id } });
  if (existing) return existing.id;
  return prisma.$transaction(async (tx: any) => {
    await tx.order.create({ data: order });
    await tx.orderItem.createMany({ data: items.map((item) => ({ orderId: order.id, sku: item.sku, qty: item.qty })) });
    return order.id;
  });
}

export async function redeemResetToken(prisma: any, tokenId: string, newPasswordHash: string) {
  const token = await prisma.resetToken.findUnique({ where: { id: tokenId } });
  if (!token || token.usedAt) {
    throw new Error('token already used');
  }
  await prisma.resetToken.update({ where: { id: tokenId }, data: { usedAt: new Date() } });
  await prisma.user.update({ where: { id: token.userId }, data: { passwordHash: newPasswordHash } });
}

export async function redeemResetTokenGuarded(prisma: any, tokenId: string, newPasswordHash: string) {
  return prisma.$transaction(async (tx: any) => {
    const claimed = await tx.resetToken.updateMany({
      where: { id: tokenId, usedAt: null },
      data: { usedAt: new Date() },
    });
    if (claimed.count !== 1) {
      throw new Error('token already used');
    }
    const token = await tx.resetToken.findUnique({ where: { id: tokenId } });
    await tx.user.update({ where: { id: token.userId }, data: { passwordHash: newPasswordHash } });
  });
}
