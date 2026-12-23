* functions
.param f(x)='x*2'
.param a=1 g(x,y)='f(x)+y' b='g(a,2)' h()=3
.param bad(x)='x*'
R1 p q 'g(b,1)'
R2 p q r='h()'
