import { Routes, Route, Navigate } from 'react-router-dom';
import { useAuthStore } from '@/store/auth';
import Layout from '@/components/Layout/Layout';
import MobileLayout from '@/components/Layout/MobileLayout';
import { useMobileLayout } from '@/hooks/useMobileLayout';
import Login from '@/pages/Login';
import MobileSettings from '@/pages/MobileSettings';
import Dashboard from '@/pages/Dashboard';
import ProjectList from '@/pages/Projects/ProjectList';
import ProjectDetail from '@/pages/Projects/ProjectDetail';
import ChatList from '@/pages/Chat/ChatList';
import ChatView from '@/pages/Chat/ChatView';
import CronList from '@/pages/Cron/CronList';
import SystemConfig from '@/pages/System/Config';
import ProviderList from '@/pages/Providers/ProviderList';
import SkillList from '@/pages/Skills/SkillList';

function ProtectedRoute({ children }: { children: React.ReactNode }) {
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);
  if (!isAuthenticated) return <Navigate to="/login" replace />;
  return <>{children}</>;
}

export default function App() {
  const isAuthenticated = useAuthStore((s) => s.isAuthenticated);
  const mobile = useMobileLayout();

  return (
    <Routes>
      <Route path="/login" element={isAuthenticated ? <Navigate to="/" replace /> : <Login mobile={mobile} />} />
      <Route element={<ProtectedRoute>{mobile ? <MobileLayout /> : <Layout />}</ProtectedRoute>}>
        <Route index element={<Dashboard mobile={mobile} />} />
        <Route path="projects" element={<ProjectList />} />
        <Route path="projects/:name" element={<ProjectDetail mobile={mobile} />} />
        <Route path="chat" element={<ChatList />} />
        <Route path="chat/:name/:sessionId?" element={<ChatView mobile={mobile} />} />
        <Route path="cron" element={<CronList />} />
        <Route path="settings" element={mobile ? <MobileSettings /> : <Navigate to="/system" replace />} />
        <Route path="providers" element={mobile ? <Navigate to="/projects" replace /> : <ProviderList />} />
        <Route path="skills" element={mobile ? <Navigate to="/" replace /> : <SkillList />} />
        <Route path="system" element={mobile ? <Navigate to="/settings" replace /> : <SystemConfig />} />
      </Route>
    </Routes>
  );
}
