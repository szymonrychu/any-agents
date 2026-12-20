import { useParams } from "@tanstack/react-router";
import { useState } from "react";
import {
  useArchiveChannel,
  useChannelHistory,
  useChannelMembers,
  useChannels,
  useCreateChannel,
  useInviteToChannel,
  useMarkRead,
  useMessagesRoles,
  useMessageStream,
  useMessageThread,
  usePostMessage,
  useRemoveFromChannel,
  useUnarchiveChannel,
  useUnread,
} from "@/api";
import type { Channel, ChannelMessage, ChannelUnread } from "@/api";
import { QueryGate } from "@/app/LoadProblem";
import { PaneHeader } from "@/app/PaneHeader";
import { RailDivider, RailQuery } from "@/app/RailLane";
import { RailStack } from "@/app/RailStack";
import type { RailLevel } from "@/app/RailStack";
import { Banner, Button, Dialog, Isolate, RailTile, Switch, TextArea, TextField } from "@/ui";
import { TenantPicker } from "../tenants/TenantPicker";
import "./messages.css";

export default function Messages() {
  return <MessagesView />;
}

const unreadLabel = (u: ChannelUnread | undefined) => (u && u.unread > 0 ? (u.mentions > 0 ? `@${u.mentions}` : String(u.unread)) : undefined);

export function MessagesView() {
  const [archived, setArchived] = useState(false);
  const [creating, setCreating] = useState(false);
  const { channel: routed } = useParams({ strict: false });
  const open = routed ? decodeURIComponent(routed) : "";
  const { admin } = useMessagesRoles();
  const channels = useChannels(archived);
  const unread = useUnread().data ?? [];
  useMessageStream(open);
  const current = channels.data?.find((c) => c.name === open);
  const tenant = <TenantPicker service="messages" />;
  const tile = (c: Channel) => {
    const u = unread.find((x) => x.channel === c.name);
    const badge = unreadLabel(u);
    return <RailTile key={c.id} href={`/messages/${encodeURIComponent(c.name)}`} label={c.name} aria-label={badge ? `${c.name}, ${u!.unread} unread` : undefined} badge={badge} selected={c.name === open} />;
  };
  const lane = (
    <>
      {admin && <RailTile label="New" aria-label="New channel" icon="add" onClick={() => setCreating(true)} />}
      <RailTile label={archived ? "Hide archived" : "Show archived"} icon={archived ? "visibility_off" : "visibility"} onClick={() => setArchived(!archived)} />
      <RailDivider />
      {creating && <NewChannel onClose={() => setCreating(false)} />}
      <RailQuery query={channels} what="channels">
        {(list) => (
          <>
            {list.filter((c) => c.kind === "channel").map(tile)}
            <RailDivider />
            {list.filter((c) => c.kind === "dm").map(tile)}
          </>
        )}
      </RailQuery>
    </>
  );
  const levels: RailLevel[] = [{ id: "channels", kind: "lane", title: "Channels", href: "/messages", content: lane }];
  if (open) {
    levels.push({
      id: "channel",
      kind: "detail",
      title: open,
      href: "/messages",
      backLabel: "Back to channels",
      content: (
        <div className="msg-detail">
          <div className="pane-tenant">{tenant}</div>
          {current ? <ChannelPane key={current.name} channel={current} admin={admin} /> : <p className="type-body-medium msg-muted">Pick a channel to read it.</p>}
        </div>
      ),
    });
  }
  return (
    <RailStack
      label="Messages"
      levels={levels}
      placeholder={
        <div className="panel-hint">
          {tenant}
          <p className="type-body-medium">Pick a channel to read it.</p>
        </div>
      }
    />
  );
}

function ChannelPane({ channel, admin }: { channel: Channel; admin: boolean }) {
  const history = useChannelHistory(channel.name);
  const archive = useArchiveChannel();
  const unarchive = useUnarchiveChannel();
  const [thread, setThread] = useState("");
  const [inviting, setInviting] = useState(false);
  const pages = history.data?.pages ?? [];
  const items = [...pages].reverse().flatMap((p) => p.items);
  useMarkRead(channel.name, items.at(-1)?.cursor ?? "");
  const writable = channel.state === "open";
  const failed = archive.error ?? unarchive.error;
  return (
    <section className="msg-channel">
      <PaneHeader title={channel.name} subtitle={channel.topic || undefined} />
      {admin && (
        <div className="msg-actions">
          {writable && channel.kind === "channel" && (
            <Button variant="tonal" onClick={() => archive.mutate(channel.name)} disabled={archive.isPending}>
              Archive
            </Button>
          )}
          {!writable && (
            <Button variant="tonal" onClick={() => unarchive.mutate(channel.name)} disabled={unarchive.isPending}>
              Unarchive
            </Button>
          )}
          <Button variant="tonal" icon="add" onClick={() => setInviting(true)}>
            Invite
          </Button>
        </div>
      )}
      {failed && (
        <Banner tone="error" title="That did not work">
          {failed.message}
        </Banner>
      )}
      {inviting && <Invite channel={channel.name} onClose={() => setInviting(false)} />}
      <QueryGate query={history} what="The messages did not load">
        {() => (
          <>
            {history.hasNextPage && (
              <div>
                <Button variant="text" onClick={() => void history.fetchNextPage()} disabled={history.isFetchingNextPage}>
                  Load older
                </Button>
              </div>
            )}
            {items.length === 0 && <p className="type-body-medium msg-muted">No messages yet.</p>}
            <ol className="msg-list">
              {items.map((m) => (
                <li key={m.id}>
                  <MessageLine message={m} />
                  {m.replyCount > 0 && (
                    <Button variant="text" onClick={() => setThread(thread === m.id ? "" : m.id)}>
                      {m.replyCount === 1 ? "1 reply" : `${m.replyCount} replies`}
                    </Button>
                  )}
                  {thread === m.id && <Thread channel={channel.name} id={m.id} writable={writable} />}
                </li>
              ))}
            </ol>
          </>
        )}
      </QueryGate>
      {writable && <PostBox channel={channel.name} label="Message" />}
      <Members channel={channel.name} admin={admin} />
    </section>
  );
}

function MessageLine({ message }: { message: ChannelMessage }) {
  return (
    <div className="msg-line">
      <div className="type-label-medium msg-muted">
        <Isolate>{message.senderName}</Isolate>
        {message.senderAdmin ? " (owner)" : ""} {new Date(message.createdAt).toLocaleString()}
      </div>
      <div className="type-body-medium msg-body">
        <Isolate>{message.body}</Isolate>
      </div>
    </div>
  );
}

function Thread({ channel, id, writable }: { channel: string; id: string; writable: boolean }) {
  const thread = useMessageThread(channel, id);
  return (
    <div className="msg-thread">
      <QueryGate query={thread} what="The replies did not load">
        {(t) => (
          <ol className="msg-list">
            {t.items.map((m) => (
              <li key={m.id}>
                <MessageLine message={m} />
              </li>
            ))}
          </ol>
        )}
      </QueryGate>
      {writable && <PostBox channel={channel} replyTo={id} label="Reply" />}
    </div>
  );
}

function PostBox({ channel, replyTo, label }: { channel: string; replyTo?: string; label: string }) {
  const post = usePostMessage(channel);
  const [body, setBody] = useState("");
  const send = () => post.mutate({ body: body.trim(), ...(replyTo ? { replyTo } : {}) }, { onSuccess: () => setBody("") });
  return (
    <div className="msg-post">
      {post.error && (
        <Banner tone="error" title="It was not sent">
          {post.error.message}
        </Banner>
      )}
      <TextArea label={label} value={body} onChange={(e) => setBody(e.target.value)} />
      <div>
        <Button variant="filled" icon="send" onClick={send} disabled={post.isPending || !body.trim()}>
          Send
        </Button>
      </div>
    </div>
  );
}

function Members({ channel, admin }: { channel: string; admin: boolean }) {
  const members = useChannelMembers(channel);
  const remove = useRemoveFromChannel(channel);
  return (
    <div className="msg-members">
      <h3 className="type-title-small">Members</h3>
      <QueryGate query={members} what="The members did not load">
        {(list) => (
          <ul className="msg-list">
            {list.map((m) => (
              <li key={m.id} className="msg-member">
                <span className="type-body-medium">
                  <Isolate>{m.name}</Isolate>
                </span>
                <span className="type-label-medium msg-muted">{m.trigger === "all" ? "every message" : "mentions"}</span>
                {admin && (
                  <Button variant="text" onClick={() => remove.mutate(m.id)} disabled={remove.isPending}>
                    Remove
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
      </QueryGate>
    </div>
  );
}

function NewChannel({ onClose }: { onClose: () => void }) {
  const create = useCreateChannel();
  const [name, setName] = useState("");
  const [topic, setTopic] = useState("");
  return (
    <Dialog
      open
      title="New channel"
      onClose={onClose}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={create.isPending}>
            Cancel
          </Button>
          <Button variant="filled" disabled={create.isPending || !name.trim()} onClick={() => create.mutate({ name: name.trim(), topic: topic.trim() }, { onSuccess: onClose })}>
            Create
          </Button>
        </>
      }
    >
      <div className="msg-form">
        {create.error && (
          <Banner tone="error" title="It was not created">
            {create.error.message}
          </Banner>
        )}
        <TextField label="Name" value={name} onChange={(e) => setName(e.target.value)} />
        <TextField label="Topic" value={topic} onChange={(e) => setTopic(e.target.value)} />
      </div>
    </Dialog>
  );
}

function Invite({ channel, onClose }: { channel: string; onClose: () => void }) {
  const invite = useInviteToChannel(channel);
  const [session, setSession] = useState("");
  const [all, setAll] = useState(false);
  return (
    <Dialog
      open
      title="Invite a session"
      onClose={onClose}
      actions={
        <>
          <Button variant="text" onClick={onClose} disabled={invite.isPending}>
            Cancel
          </Button>
          <Button variant="filled" disabled={invite.isPending || !session.trim()} onClick={() => invite.mutate({ session: session.trim(), trigger: all ? "all" : "mention" }, { onSuccess: onClose })}>
            Invite
          </Button>
        </>
      }
    >
      <div className="msg-form">
        {invite.error && (
          <Banner tone="error" title="It was not invited">
            {invite.error.message}
          </Banner>
        )}
        <TextField label="Session" value={session} onChange={(e) => setSession(e.target.value)} />
        <Switch label="Deliver every message, not only mentions" checked={all} onChange={setAll} />
      </div>
    </Dialog>
  );
}
