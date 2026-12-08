// Source-only Inertia page fixture; API tests use the JSON page protocol.
export default function Orders({ orders }: { orders: { id: number; total: number }[] }) {
 return <ul>{orders.map(order => <li key={order.id}>{order.total}</li>)}</ul>
}
